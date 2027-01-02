package assistant

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const ChatGPTPreset = "chatgpt-plan"

// ChatGPTEffort normalizes an explicit model request. The empty value
// leaves the choice to the selected model.
func ChatGPTEffort(s string) string {
	switch s {
	case "low", "medium", "high":
		return s
	}
	return ""
}

const chatHostKey = "host-id"
const chatAccountLimit = 12

var ErrChatSignedOut = errors.New("sign in with ChatGPT in AI assistant settings")

type chatSession struct {
	Subject, Email, Client          string
	Access, Refresh, IDToken, Scope string
	Expires                         time.Time
}

// ChatAccounts keeps OAuth credentials separate from API keys and never
// enables plaintext persistence, even if API keys use that option.
type ChatAccounts struct {
	ks       *KeyStore
	client   *http.Client
	mu       sync.Mutex // serializes credential changes and rotating refreshes
	runs     map[string]context.Context
	cancel   map[string]context.CancelFunc
	disabled map[string]bool // fail closed if clearing a session on disk fails
}

func OpenChatAccounts(dir string, prot Protector) *ChatAccounts {
	return &ChatAccounts{ks: openKeyStore(dir, "assistant-chatgpt.bin", prot), client: NewHTTPClient(), runs: map[string]context.Context{}, cancel: map[string]context.CancelFunc{}, disabled: map[string]bool{}}
}

// Account returns display-only metadata without waiting on network activity.
func (a *ChatAccounts) Account(id string) (email string, signedIn bool) {
	s := a.read(id)
	return s.Email, s.Access != ""
}
func (a *ChatAccounts) Mode() KeyMode { return a.ks.Mode() }

func (a *ChatAccounts) read(id string) (s chatSession) {
	if chatIDValid(id) {
		if raw, ok := a.ks.Get(id); ok {
			if json.Unmarshal([]byte(raw), &s) != nil || s.Client != id {
				return chatSession{}
			}
		}
	}
	return s
}
func (a *ChatAccounts) put(s chatSession) error {
	b, err := json.Marshal(s)
	if err != nil || a.ks.Set(s.Client, string(b)) != nil {
		return errors.New("could not save the ChatGPT session in protected storage")
	}
	return nil
}
func (a *ChatAccounts) host() (string, error) {
	if id, ok := a.ks.Get(chatHostKey); ok {
		return id, nil
	}
	b, _ := chatEncoding.DecodeString(chatRandom())
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	h := hex.EncodeToString(b[:16])
	id := "urn:uuid:" + h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
	return id, a.ks.Set(chatHostKey, id)
}

// SignIn uses the system browser and a temporary loopback HTTP listener.
// A nonempty id reauthorizes only the previously verified account.
func (a *ChatAccounts) SignIn(ctx context.Context, open func(string) error, id string) (clientID string, models []ModelInfo, err error) {
	a.mu.Lock()
	previous := a.read(id)
	count := 0
	for _, k := range a.ks.IDs() {
		if chatIDValid(k) {
			count++
		}
	}
	host, hostErr := a.host()
	a.mu.Unlock()
	if hostErr != nil {
		return "", nil, errors.New("could not open protected storage for ChatGPT")
	}
	if id == "" && count >= chatAccountLimit {
		return "", nil, errors.New("too many saved ChatGPT accounts")
	}
	if id != "" && previous.Subject == "" {
		return "", nil, errors.New("no saved ChatGPT account; use Continue with ChatGPT")
	}
	cb, verifier, nonce, redirect, err := chatAuthorizeCode(ctx, open, host, id)
	if err != nil {
		return "", nil, err
	}
	parentCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var g chatGrant
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {cb.id}, "code": {cb.code}, "code_verifier": {verifier}, "redirect_uri": {redirect}, "resource": {chatResource}}
	if chatJSON(ctx, a.client, chatToken, form, "", &g) != nil || !g.valid() || g.Refresh == "" || g.IDToken == "" {
		return "", nil, errChatOAuth
	}
	if !chatPermission(g.Scope) {
		return "", nil, errChatScope
	}
	sub, email, err := chatIdentity(ctx, a.client, g.IDToken, cb.id, nonce, time.Now())
	if err != nil {
		return "", nil, err
	}
	if id != "" && previous.Subject != sub {
		return "", nil, errChatIdentity
	}
	s := chatSession{Subject: sub, Email: email, Client: cb.id, Access: g.Access, Refresh: g.Refresh, IDToken: g.IDToken, Scope: g.Scope, Expires: time.Now().Add(time.Duration(g.TTL) * time.Second)}
	a.mu.Lock()
	if saved := a.read(cb.id); saved.Subject != "" && (saved.Subject != sub || id == "") {
		a.mu.Unlock()
		return "", nil, errChatIdentity
	}
	err = a.put(s)
	if err == nil {
		delete(a.disabled, cb.id)
		a.endRuns(cb.id)
	}
	a.mu.Unlock()
	if err != nil {
		return "", nil, err
	}
	models, err = a.Provider(cb.id, false).ListModels(parentCtx)
	return cb.id, models, err // account is connected even if catalog is temporarily unavailable
}

func (a *ChatAccounts) endRuns(id string) {
	if stop := a.cancel[id]; stop != nil {
		stop()
	}
	delete(a.cancel, id)
	delete(a.runs, id)
}

// SignOut cancels streams and serializes revocation with token refresh.
func (a *ChatAccounts) SignOut(ctx context.Context, id string) (revoked bool, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.read(id)
	if s.Subject == "" {
		return true, nil
	}
	a.disabled[id] = true
	a.endRuns(id)
	revoked = s.Refresh == ""
	if !revoked {
		form := url.Values{"token": {s.Refresh}, "token_type_hint": {"refresh_token"}, "client_id": {s.Client}}
		for i := 0; i < 2 && !revoked; i++ {
			req, stop := context.WithTimeout(ctx, 6*time.Second)
			revoked = chatJSON(req, a.client, chatRevoke, form, "", nil) == nil
			stop()
			if !revoked && i == 0 {
				select {
				case <-ctx.Done():
				case <-time.After(500 * time.Millisecond):
				}
			}
		}
	}
	s.Access, s.Refresh, s.IDToken, s.Scope = "", "", "", ""
	s.Expires = time.Time{}
	return revoked, a.put(s)
}

func (a *ChatAccounts) access(ctx context.Context, id string) (string, context.Context, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	s := a.read(id)
	if a.disabled[id] || s.Access == "" || !chatPermission(s.Scope) {
		return "", nil, ErrChatSignedOut
	}
	if time.Until(s.Expires) <= time.Minute {
		if s.Refresh == "" {
			return "", nil, ErrChatSignedOut
		}
		ctx, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		var g chatGrant
		form := url.Values{"grant_type": {"refresh_token"}, "client_id": {s.Client}, "refresh_token": {s.Refresh}, "resource": {chatResource}}
		if chatJSON(ctx, a.client, chatToken, form, "", &g) != nil || !g.valid() {
			return "", nil, errors.New("could not renew the ChatGPT session; try again or sign in again")
		}
		if g.Scope != "" {
			if !chatPermission(g.Scope) {
				return "", nil, errChatScope
			}
			s.Scope = g.Scope
		}
		s.Access = g.Access
		s.Expires = time.Now().Add(time.Duration(g.TTL) * time.Second)
		if g.Refresh != "" {
			s.Refresh = g.Refresh
		}
		if err := a.put(s); err != nil {
			return "", nil, err
		}
	}
	if a.runs[id] == nil {
		a.runs[id], a.cancel[id] = context.WithCancel(context.Background())
	}
	return s.Access, a.runs[id], nil
}

func (a *ChatAccounts) Provider(id string, noImages bool) Provider {
	return &chatProvider{accounts: a, id: id, noImages: noImages}
}

type chatProvider struct {
	accounts *ChatAccounts
	id       string
	noImages bool
}

func (p *chatProvider) API() API { return APIResponses }
func (p *chatProvider) Stream(ctx context.Context, r *Request, emit func(Event)) (*Response, error) {
	key, sess, err := p.accounts.access(ctx, p.id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(sess, cancel)()
	if sess.Err() != nil {
		return nil, ErrChatSignedOut
	}
	o := Responses{Endpoint: Endpoint{BaseURL: chatResource, Key: key, Client: p.accounts.client}, NoImages: p.noImages, ChatGPTPlan: true}
	safe := *r
	safe.MaxTokens = 0
	safe.Reasoning = ChatGPTEffort(r.Reasoning)
	return o.Stream(ctx, &safe, emit)
}
func (p *chatProvider) ListModels(ctx context.Context) ([]ModelInfo, error) {
	key, sess, err := p.accounts.access(ctx, p.id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	defer context.AfterFunc(sess, cancel)()
	if sess.Err() != nil {
		return nil, ErrChatSignedOut
	}
	var list struct {
		Models []struct {
			Slug       string
			Name       string `json:"display_name"`
			Visibility string
		}
	}
	if err := chatJSON(ctx, p.accounts.client, chatResource+"/models", nil, key, &list); err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0)
	seen := map[string]bool{}
	for _, m := range list.Models {
		if id := cleanModelID(m.Slug); m.Visibility == "list" && id != "" && !seen[id] {
			out = append(out, ModelInfo{ID: id, Name: oneLineCut(m.Name, 80)})
			seen[id] = true
			if len(out) >= maxStoredModels {
				break
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the ChatGPT account returned no selectable models")
	}
	return out, nil
}
