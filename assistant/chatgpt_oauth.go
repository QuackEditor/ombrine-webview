package assistant

// An OAuth public client for OpenAI's documented open-source ChatGPT plan
// flow. Nothing in this package reuses another client's credentials.

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	chatIssuer    = "https://auth.openai.com"
	chatAuthorize = chatIssuer + "/api/accounts/authorize"
	chatToken     = chatIssuer + "/api/accounts/oauth/token"
	chatJWKS      = chatIssuer + "/.well-known/jwks.json"
	chatRevoke    = chatIssuer + "/api/accounts/oauth/revoke"
	chatResource  = "https://api.openai.com/v1"
	chatScope     = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
	chatCallback  = "/auth/callback"
)

var chatEncoding = base64.RawURLEncoding.Strict()
var errChatIdentity = errors.New("could not verify the ChatGPT account identity")
var errChatOAuth = errors.New("ChatGPT authorization did not complete; try signing in again")
var errChatScope = errors.New("ChatGPT plan usage was not granted")
var errChatDenied = errors.New("ChatGPT authorization was declined")

// Fresh OAuth secrets must never fall back to predictable randomness.
func chatRandom() string {
	var b [32]byte
	rand.Read(b[:])
	return chatEncoding.EncodeToString(b[:])
}

func chatIDValid(s string) bool {
	if !strings.HasPrefix(s, "oaiapp_") || len(s) <= 7 || len(s) > 160 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

type chatGrant struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	IDToken string `json:"id_token"`
	Type    string `json:"token_type"`
	Scope   string `json:"scope"`
	TTL     int64  `json:"expires_in"`
}

func (g chatGrant) valid() bool {
	return g.TTL > 60 && g.TTL <= 86400*7 && strings.EqualFold(g.Type, "bearer") && len(g.Access) > 0 && len(g.Access) <= 16384 && !strings.ContainsAny(g.Access, " \r\n\t\x00") && len(g.Refresh) <= 16384 && len(g.IDToken) <= 16384
}
func chatPermission(scope string) bool {
	var direct, invoke bool
	for _, s := range strings.Fields(scope) {
		direct = direct || s == "chatgpt.tokens.use.direct"
		invoke = invoke || s == "resource.invoke"
	}
	return direct && invoke
}

func chatJSON(ctx context.Context, client *http.Client, endpoint string, form url.Values, bearer string, out any) error {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return errChatOAuth
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req)
	if err != nil || resp == nil {
		if bearer != "" {
			if ctx.Err() != nil {
				return errors.New("the ChatGPT model request timed out or was cancelled")
			}
			return errors.New("could not connect to the ChatGPT model endpoint")
		}
		return errChatOAuth
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if bearer != "" {
			switch resp.StatusCode {
			case 401:
				return errors.New("ChatGPT rejected the session (HTTP 401); sign out and sign in again")
			case 403:
				return errors.New("ChatGPT denied model access (HTTP 403); check plan usage permission and workspace policy")
			case 429:
				return errors.New("ChatGPT is rate-limiting model requests (HTTP 429); try later")
			}
			return fmt.Errorf("the ChatGPT model endpoint returned HTTP %d", resp.StatusCode)
		}
		return errChatOAuth
	}
	if out == nil {
		return nil
	}
	limit := 512 << 10
	if bearer != "" {
		limit = 4 << 20
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil || len(b) > limit || json.Unmarshal(b, out) != nil {
		if bearer != "" {
			if len(b) > limit {
				return errors.New("the ChatGPT model catalog exceeded 4 MiB")
			}
			if err != nil {
				return errors.New("the ChatGPT model catalog could not be read completely")
			}
			return errors.New("the ChatGPT model endpoint returned an unexpected response")
		}
		return errChatOAuth
	}
	return nil
}

// Pin issuer, endpoint and RS256; do not honor JWT-provided key URLs.
// This narrow OIDC verifier accepts only the OpenAI token shape. Time,
// audience, authorized party and nonce are checked after signature validation.
func chatIdentity(ctx context.Context, client *http.Client, raw, id, nonce string, now time.Time) (subject, email string, err error) {
	parts := strings.SplitN(raw, ".", 4)
	if len(parts) != 3 || len(raw) > 16384 {
		return "", "", errChatIdentity
	}
	var head struct {
		Alg  string
		Kid  string
		Crit json.RawMessage
	}
	var claims struct {
		Iss   string
		Sub   string
		Email string
		Nonce string
		Azp   string
		Aud   json.RawMessage
		Exp   int64
		Iat   int64
		Nbf   int64
	}
	decode := func(s string, v any) bool {
		b, e := chatEncoding.DecodeString(s)
		return e == nil && json.Unmarshal(b, v) == nil
	}
	if !decode(parts[0], &head) || head.Alg != "RS256" || head.Kid == "" || len(head.Kid) > 256 || head.Crit != nil {
		return "", "", errChatIdentity
	}
	var set struct {
		Keys []struct{ Kty, Use, Alg, Kid, N, E string }
	}
	if chatJSON(ctx, client, chatJWKS, nil, "", &set) != nil {
		return "", "", errChatIdentity
	}
	sig, e := chatEncoding.DecodeString(parts[2])
	if e != nil {
		return "", "", errChatIdentity
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	verified := false
	for _, k := range set.Keys {
		if k.Kid != head.Kid || k.Kty != "RSA" || k.Use != "" && k.Use != "sig" || k.Alg != "" && k.Alg != "RS256" || len(k.N) > 1400 || len(k.E) > 6 {
			continue
		}
		n, en := chatEncoding.DecodeString(k.N)
		ex, ee := chatEncoding.DecodeString(k.E)
		if en != nil || ee != nil || len(ex) == 0 || len(ex) > 4 {
			continue
		}
		mod := new(big.Int).SetBytes(n)
		exp := new(big.Int).SetBytes(ex).Int64()
		if mod.BitLen() < 2048 || mod.BitLen() > 8192 || exp < 3 || exp > 2147483647 || exp%2 == 0 {
			continue
		}
		if rsa.VerifyPKCS1v15(&rsa.PublicKey{N: mod, E: int(exp)}, crypto.SHA256, digest[:], sig) == nil {
			verified = true
			break
		}
	}
	if !verified || !decode(parts[1], &claims) {
		return "", "", errChatIdentity
	}
	var aud []string
	if json.Unmarshal(claims.Aud, &aud) != nil {
		var a string
		if json.Unmarshal(claims.Aud, &a) != nil {
			return "", "", errChatIdentity
		}
		aud = []string{a}
	}
	// An ID token for this flow must be for this client alone.
	if len(aud) != 1 || aud[0] != id || claims.Azp != "" && claims.Azp != id || claims.Iss != chatIssuer || claims.Sub == "" || len(claims.Sub) > 512 || claims.Exp <= now.Unix() || claims.Iat <= 0 || claims.Iat > now.Add(time.Minute).Unix() || claims.Nbf > now.Add(time.Minute).Unix() || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 {
		return "", "", errChatIdentity
	}
	return claims.Sub, oneLineCut(claims.Email, 100), nil
}

type chatCallbackResult struct {
	code, id string
	err      error
}

func chatAuthorizeCode(ctx context.Context, open func(string) error, host, clientID string) (result chatCallbackResult, verifier, nonce, redirect string, err error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return result, "", "", "", errors.New("could not start the ChatGPT sign-in callback")
	}
	defer ln.Close()
	state := chatRandom()
	verifier = chatRandom()
	nonce = chatRandom()
	cb := make(chan chatCallbackResult, 1)
	redirect = "http://" + ln.Addr().String() + chatCallback
	srv := &http.Server{ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 2 * time.Second, MaxHeaderBytes: 16 << 10}
	// Only a state-bound, single-use GET can complete this attempt.
	used := make(chan struct{}, 1)
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Host != ln.Addr().String() || r.Method != http.MethodGet || r.URL.EscapedPath() != chatCallback || len(r.URL.RawQuery) > 8192 {
			http.NotFound(w, r)
			return
		}
		q, e := url.ParseQuery(r.URL.RawQuery)
		if e != nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid sign-in callback", 400)
			return
		}
		for _, k := range []string{"code", "client_id", "error"} {
			if len(q[k]) > 1 {
				http.Error(w, "Invalid sign-in callback", 400)
				return
			}
		}
		select {
		case used <- struct{}{}:
		default:
			http.Error(w, "Sign-in callback already used", 409)
			return
		}
		c := chatCallbackResult{code: q.Get("code"), id: q.Get("client_id")}
		if q.Get("error") != "" {
			c.err = errChatDenied
		} else {
			if c.id == "" {
				c.id = clientID
			}
			if !chatIDValid(c.id) || clientID != "" && c.id != clientID || c.code == "" || len(c.code) > 4096 {
				c.err = errChatOAuth
			}
		}
		_, _ = io.WriteString(w, "Return to Ombrine to see the sign-in result. You can close this tab.")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		cb <- c
	})
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "redirect_uri": {redirect}, "scope": {chatScope}, "resource": {chatResource}, "ext_agent_host_id": {host}, "state": {state}, "nonce": {nonce}, "code_challenge_method": {"S256"}, "code_challenge": {chatEncoding.EncodeToString(challenge[:])}}
	if clientID == "" {
		q.Set("client_id", "dynamic_agent_client")
		q.Set("agent_name_hint", "Ombrine")
	} else {
		q.Set("client_id", clientID)
	}
	if open(chatAuthorize+"?"+q.Encode()) != nil {
		return result, "", "", "", errors.New("could not open a browser for ChatGPT sign-in")
	}
	select {
	case result = <-cb:
		return result, verifier, nonce, redirect, result.err
	case <-ctx.Done():
		return result, "", "", "", errors.New("ChatGPT sign-in was cancelled or timed out")
	}
}
