package assistant

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type chatTransport func(*http.Request) (*http.Response, error)

func (f chatTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func chatTestResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestChatGPTRegistration(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(v any) string { b, _ := json.Marshal(v); return chatEncoding.EncodeToString(b) }
	const id = "oaiapp_integration_test"
	makeToken := func(nonce string, edit func(map[string]any)) string {
		claims := map[string]any{"iss": chatIssuer, "sub": "verified-account", "aud": id, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "email": "test@example.invalid", "nonce": nonce}
		if edit != nil {
			edit(claims)
		}
		signed := encode(map[string]string{"alg": "RS256", "kid": "test"}) + "." + encode(claims)
		d := sha256.Sum256([]byte(signed))
		sig, e := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, d[:])
		if e != nil {
			t.Fatal(e)
		}
		return signed + "." + chatEncoding.EncodeToString(sig)
	}
	keys := map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig", "n": chatEncoding.EncodeToString(private.N.Bytes()), "e": chatEncoding.EncodeToString(big.NewInt(int64(private.E)).Bytes())}}}
	kb, _ := json.Marshal(keys)
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	a := OpenChatAccounts(t.TempDir(), nil)
	var auth url.Values
	serve := func(raw string) error {
		u, e := url.Parse(raw)
		if e != nil {
			return e
		}
		auth = u.Query()
		if u.Host != "auth.openai.com" || auth.Get("client_id") != "dynamic_agent_client" || auth.Get("agent_name_hint") != "Ombrine" || !strings.HasPrefix(auth.Get("ext_agent_host_id"), "urn:uuid:") {
			return fmt.Errorf("invalid authorize parameters")
		}
		cb := auth.Get("redirect_uri")
		for _, attempt := range []struct {
			q    url.Values
			code int
		}{{url.Values{"state": {"wrong"}, "code": {"not-used"}}, 400}, {url.Values{"state": {auth.Get("state")}, "code": {"code"}, "client_id": {id}}, 200}} {
			r, e := http.Get(cb + "?" + attempt.q.Encode())
			if e != nil {
				return e
			}
			r.Body.Close()
			if r.StatusCode != attempt.code {
				return fmt.Errorf("callback gave %d", r.StatusCode)
			}
		}
		return nil
	}
	var mx sync.Mutex
	refreshes, revokes := 0, 0
	a.client = &http.Client{Transport: chatTransport(func(r *http.Request) (*http.Response, error) {
		mx.Lock()
		defer mx.Unlock()
		switch r.URL.String() {
		case chatToken:
			_ = r.ParseForm()
			if r.Form.Get("client_id") != id || r.Form.Get("resource") != chatResource {
				t.Error("token exchange client/resource mismatch")
			}
			ttl := 3600
			token, renewal := "first-access", "first-refresh"
			if r.Form.Get("grant_type") == "authorization_code" {
				sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if chatEncoding.EncodeToString(sum[:]) != auth.Get("code_challenge") || r.Form.Get("redirect_uri") != auth.Get("redirect_uri") || r.Form.Get("code") != "code" {
					t.Error("PKCE or callback mismatch")
				}
			} else {
				refreshes++
				if r.Form.Get("refresh_token") != "first-refresh" {
					t.Error("wrong refresh credential")
				}
				token, renewal = "rotated-access", "rotated-refresh"
			}
			b, _ := json.Marshal(chatGrant{Access: token, Refresh: renewal, IDToken: makeToken(auth.Get("nonce"), nil), TTL: int64(ttl), Type: "Bearer", Scope: chatScope})
			return chatTestResponse(string(b)), nil
		case chatJWKS:
			return chatTestResponse(string(kb)), nil
		case chatResource + "/models":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				t.Error("missing bearer")
			}
			return chatTestResponse(`{"models":[{"slug":"shown","display_name":"Shown","visibility":"list"},{"slug":"hidden","visibility":"hide"}]}`), nil
		case chatResource + "/responses":
			var req map[string]json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&req)
			if r.Header.Get("Authorization") != "Bearer rotated-access" || string(req["stream"]) != "true" || string(req["store"]) != "false" || !strings.Contains(string(req["tools"]), `"type":"namespace"`) || req["max_output_tokens"] != nil || string(req["reasoning"]) != `{"effort":"high"}` {
				t.Errorf("unexpected Responses wire shape")
			}
			res := chatTestResponse("data: {\"type\":\"response.output_text.delta\",\"delta\":\"Hello\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n")
			res.Header.Set("Content-Type", "text/event-stream")
			return res, nil
		case chatRevoke:
			revokes++
			_ = r.ParseForm()
			if r.Form.Get("token") != "rotated-refresh" {
				t.Error("did not revoke latest refresh token")
			}
			return chatTestResponse(""), nil
		default:
			return nil, fmt.Errorf("unexpected URL")
		}
	})}
	got, models, err := a.SignIn(ctx, serve, "")
	if err != nil || got != id || len(models) != 1 || models[0].ID != "shown" {
		t.Fatalf("sign-in: %v, %v", models, err)
	}
	for _, edit := range []func(map[string]any){func(m map[string]any) { m["aud"] = "other" }, func(m map[string]any) { m["iss"] = "https://wrong.invalid" }, func(m map[string]any) { m["nonce"] = "wrong" }, func(m map[string]any) { m["exp"] = 1 }} {
		if _, _, e := chatIdentity(ctx, a.client, makeToken(auth.Get("nonce"), edit), id, auth.Get("nonce"), time.Now()); e == nil {
			t.Fatal("accepted invalid identity claim")
		}
	}
	s := a.read(id)
	s.Expires = time.Now()
	if e := a.put(s); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Go(func() {
			if _, _, e := a.access(ctx, id); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	p := a.Provider(id, false)
	var text string
	if _, e := p.Stream(ctx, &Request{Model: "shown", Reasoning: "high", MaxTokens: 400, Tools: []ToolSpec{{Name: "test"}}, Messages: []Message{TextMessage(RoleUser, "Hello?")}}, func(e Event) {
		if e.Kind == EvText {
			text += e.Text
		}
	}); e != nil || text != "Hello" {
		t.Fatalf("stream: %q, %v", text, e)
	}
	if ok, e := a.SignOut(ctx, id); !ok || e != nil {
		t.Fatalf("sign out: %v %v", ok, e)
	}
	if _, ok := a.Account(id); ok || a.read(id).Subject == "" || refreshes != 1 || revokes != 1 {
		t.Fatal("incorrect session lifecycle")
	}
	if _, _, e := a.access(ctx, id); e != ErrChatSignedOut {
		t.Fatal("signed-out account still usable")
	}
	if a.Mode() != KeyModeSession || a.ks.UsePlaintext() == nil {
		t.Fatal("unprotected OAuth persistence permitted")
	}
}

func TestChatGPTRejectsChangedClient(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, _, _, err := chatAuthorizeCode(ctx, func(raw string) error {
		u, _ := url.Parse(raw)
		q := u.Query()
		r, e := http.Get(q.Get("redirect_uri") + "?" + url.Values{"code": {"c"}, "client_id": {"oaiapp_other"}, "state": {q.Get("state")}}.Encode())
		if e == nil {
			r.Body.Close()
		}
		return e
	}, "urn:uuid:host", "oaiapp_original")
	if err != errChatOAuth {
		t.Fatalf("changed client was not rejected: %v", err)
	}
}

func TestChatGPTModelErrorDoesNotExposeResponse(t *testing.T) {
	client := &http.Client{Transport: chatTransport(func(*http.Request) (*http.Response, error) {
		r := chatTestResponse(`{"error":"private-token-and-account-data"}`)
		r.StatusCode = 403
		return r, nil
	})}
	var out any
	err := chatJSON(context.Background(), client, chatResource+"/models", nil, "sensitive", &out)
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("unsafe or uninformative model error")
	}
}

func TestChatGPTPlanFunctionRoundTrip(t *testing.T) {
	stream := chatTestResponse("data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"function_call\",\"namespace\":\"ombrine\",\"call_id\":\"call_1\",\"name\":\"browser_tabs\",\"arguments\":\"{}\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"model\":\"shown\"}}\n\n")
	stream.Header.Set("Content-Type", "text/event-stream")
	o := Responses{ChatGPTPlan: true}
	res, err := o.parse(stream, nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Message.Model = "shown"
	got := o.build(&Request{Model: "shown", Tools: []ToolSpec{{Name: "browser_tabs"}}, Messages: []Message{res.Message, {Role: RoleUser, Parts: []Part{{Kind: PartToolResult, Result: &ToolResult{CallID: "call_1", Content: []Part{{Kind: PartText, Text: "one tab"}}}}}}}})
	if len(got.Tools) != 1 || got.Tools[0].Type != "namespace" || len(got.Tools[0].Tools) != 1 || len(got.Input) != 2 || !strings.Contains(string(got.Input[0]), `"namespace":"ombrine"`) || !strings.Contains(string(got.Input[1]), `"call_id":"call_1"`) || !strings.Contains(string(got.Input[1]), `"output":"one tab"`) {
		t.Fatalf("unexpected round trip: %+v", got)
	}
}
