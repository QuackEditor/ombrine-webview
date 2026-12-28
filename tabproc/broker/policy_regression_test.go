package broker

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"browser/netload"
)

func TestOpaqueReviewBypasses(t *testing.T) {
	cases := []struct {
		name          string
		ct            []string
		body, nosniff string
		status        int
	}{
		{"range plain JSON", []string{"text/plain"}, `"secret":1}`, "", 206},
		{"range plain HTML", []string{"text/plain"}, `html>secret`, "", 206},
		{"range plain XML", []string{"text/plain"}, `?xml version="1.0"?>`, "", 206},
		{"plain nosniff", []string{"text/plain"}, `secret-token`, "nosniff", 200},
		{"combined type", []string{"application/json, application/json"}, `{"secret":1}`, "", 200},
		{"repeated type", []string{"text/javascript", "application/json"}, `{"secret":1}`, "", 200},
		{"combined nosniff", []string{"text/html"}, `secret-token`, "nosniff, nosniff", 200},
		{"XHTML", []string{"application/xhtml+xml"}, `<!DOCTYPE html><html xmlns="http://www.w3.org/1999/xhtml">secret`, "", 200},
		{"XML comment", []string{"application/xml"}, `<!-- c --><root>secret</root>`, "", 200},
		{"XML as HTML", []string{"text/html"}, `<?xml version="1.0"?><html>secret`, "", 200},
		{"missing HTML", nil, `<!doctype html><html>secret`, "", 200},
		{"empty XML", []string{""}, `<?xml version="1.0"?><root/>`, "", 200},
		{"missing JSON", nil, `{"secret":1}`, "", 200},
		{"missing PDF", nil, `%PDF-1.7 secret`, "", 200},
		{"missing ZIP", nil, "PK\x03\x04secret", "", 200},
		{"missing gzip", nil, "\x1f\x8b\x08secret", "", 200},
		{"missing delayed JSON", nil, strings.Repeat(" ", 600) + `{"secret":1}`, "", 200},
		{"XML suffix comment", []string{"application/example+xml"}, `<!-- c --><root/>`, "", 200},
		{"text XML HTML", []string{"text/xml"}, `<!DOCTYPE html><html>secret`, "", 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newPolicyEnv(t, nil)
			e.serve(func(w http.ResponseWriter, r *http.Request) {
				// A nil entry suppresses net/http's automatic Content-Type sniffing.
				w.Header()["Content-Type"] = c.ct
				if c.nosniff != "" {
					w.Header().Set("X-Content-Type-Options", c.nosniff)
				}
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			})
			if body, _, err := e.fetch(NetRequest{URL: e.b.URL + "/secret", Mode: "no-cors", Dest: netload.DestMedia, Header: http.Header{"Range": {"bytes=1-"}}}); !errors.Is(err, ErrBlocked) {
				t.Fatalf("body %q, error %v", body, err)
			}
		})
	}
}

func TestCombinedSafelistedHeaders(t *testing.T) {
	for _, h := range []http.Header{
		{"Range": {"bytes=0-1", "bytes=2-3"}},
		{"Accept": {strings.Repeat("a", 100), strings.Repeat("b", 100)}},
		{"Accept": {strings.Repeat("a", 100)}, "accept": {strings.Repeat("b", 100)}},
		{"Range": {"bytes=100-5"}},
		{"Content-Language": {strings.Repeat("a", 120), strings.Repeat("b", 120), strings.Repeat("c", 120), strings.Repeat("d", 120), strings.Repeat("e", 120), strings.Repeat("f", 120), strings.Repeat("g", 120), strings.Repeat("h", 120), strings.Repeat("i", 120)}},
	} {
		if names := unsafeHeaderNames(h); len(names) == 0 {
			t.Errorf("no preflight for %v", h)
		}
		e := newPolicyEnv(t, nil)
		e.serve(typed("audio/mpeg", "media"))
		if _, _, err := e.fetch(NetRequest{URL: e.b.URL + "/r", Mode: "no-cors", Dest: netload.DestMedia, Header: h}); !errors.Is(err, ErrDenied) {
			t.Errorf("no-cors %v: %v", h, err)
		}
		if got := e.requests(); len(got) != 0 {
			t.Errorf("denied headers reached peer: %v", got)
		}
	}
}

func TestCORPRedirectHops(t *testing.T) {
	for _, policy := range []string{"", "require-corp"} {
		t.Run(policy, func(t *testing.T) {
			e := newPolicyEnv(t, http.Header{"Cross-Origin-Embedder-Policy": {policy}})
			e.serve(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/image" {
					typed("image/png", "\x89PNG\r\n\x1a\n", "Cross-Origin-Resource-Policy", "cross-origin")(w, r)
					return
				}
				if policy == "" {
					w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
				}
				http.Redirect(w, r, e.b.URL+"/image", 302)
			})
			if _, _, err := e.fetch(NetRequest{URL: e.b.URL + "/hop", Mode: "no-cors", Redirect: netload.RedirectManual}); !errors.Is(err, ErrBlocked) {
				t.Fatalf("redirect CORP: %v", err)
			}
			if got := e.requests(); len(got) != 1 {
				t.Fatalf("followed blocked hop: %v", got)
			}
		})
	}
}

func TestFrameCORPUnderCOEP(t *testing.T) {
	for _, policy := range []string{"require-corp", "credentialless"} {
		t.Run(policy, func(t *testing.T) {
			e := newPolicyEnv(t, http.Header{"Cross-Origin-Embedder-Policy": {policy}})
			e.serve(typed("text/html", "<html>private"))
			r := NetRequest{URL: e.b.URL + "/frame", Mode: "navigate", Dest: netload.DestIframe, FrameParent: e.doc}
			if _, _, err := e.fetch(r); !errors.Is(err, ErrBlocked) {
				t.Fatalf("frame without CORP: %v", err)
			}
			if e.n.Docs.Len() != 1 {
				t.Fatal("blocked frame committed")
			}
			e.serve(typed("text/html", "<html>public", "Cross-Origin-Resource-Policy", "cross-origin"))
			if _, _, err := e.fetch(r); err != nil {
				t.Fatalf("allowed frame: %v", err)
			}
			r.URL = e.a.URL + "/"
			if _, _, err := e.fetch(r); err != nil {
				t.Fatalf("same-origin frame: %v", err)
			}
		})
	}
}

func TestCORPAllowedRedirect(t *testing.T) {
	e := newPolicyEnv(t, http.Header{"Cross-Origin-Embedder-Policy": {"require-corp"}})
	e.serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, e.b.URL+"/image", 302)
			return
		}
		typed("image/png", "\x89PNG\r\n\x1a\n")(w, r)
	})
	if _, _, err := e.fetch(NetRequest{URL: e.a.URL + "/go?to=" + url.QueryEscape(e.b.URL+"/hop"), Mode: "no-cors"}); err != nil {
		t.Fatal(err)
	}
}

func TestNoCORSRangeAuthority(t *testing.T) {
	e := newPolicyEnv(t, nil)
	e.serve(typed("audio/mpeg", "media"))
	for _, dest := range []netload.Destination{netload.DestEmpty, netload.DestImage, netload.DestScript, netload.DestMedia} {
		for _, method := range []string{"GET", "HEAD", "POST"} {
			_, _, err := e.fetch(NetRequest{URL: e.b.URL + "/r", Mode: "no-cors", Dest: dest, Method: method, Header: http.Header{"Range": {"bytes=1-"}}})
			allowed := dest == netload.DestMedia && method != "POST"
			if allowed && err != nil || !allowed && !errors.Is(err, ErrDenied) {
				t.Errorf("%s dest %v: %v", method, dest, err)
			}
		}
	}
}

func TestOpaqueEmbedsStillAllowed(t *testing.T) {
	for _, ct := range []string{"image/png", "image/svg+xml", "text/javascript", "text/css", "font/woff2", "audio/mpeg", "video/mp4"} {
		t.Run(ct, func(t *testing.T) {
			e := newPolicyEnv(t, nil)
			e.serve(typed(ct, "embeddable bytes", "X-Content-Type-Options", "nosniff"))
			if _, _, err := e.fetch(NetRequest{URL: e.b.URL + "/resource", Mode: "no-cors"}); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, ct := range []string{"audio/mpeg", "video/mp4"} {
		t.Run(ct+" range", func(t *testing.T) {
			e := newPolicyEnv(t, nil)
			e.serve(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", ct)
				w.Header().Set("Content-Range", "bytes 1-3/10")
				w.WriteHeader(206)
				w.Write([]byte("abc"))
			})
			body, _, err := e.fetch(NetRequest{URL: e.b.URL + "/range", Mode: "no-cors", Dest: netload.DestMedia, Header: http.Header{"Range": {"bytes=1-3"}}})
			if err != nil || string(body) != "abc" {
				t.Fatalf("media range: %q %v", body, err)
			}
		})
	}
}

// Ranges of media served as application/octet-stream still play; those
// of protected types do not.
func TestPartialOctetStream(t *testing.T) {
	r := func(ct string) *netload.Response {
		return &netload.Response{Status: http.StatusPartialContent, Header: http.Header{"Content-Type": {ct}}}
	}
	if blockOpaque(r("application/octet-stream"), []byte("\x00\x00\x00\x18ftypmp42")) {
		t.Fatal("octet-stream range blocked")
	}
	if !blockOpaque(r("text/plain"), []byte("ecret\": 1}")) {
		t.Fatal("text/plain range allowed")
	}
}

// JSON arrays and secrets under unknown types are blocked; media and
// fonts under application/octet-stream still load, nosniff or not.
// From Grok's review.
func TestOpaqueArraysAndUnknownTypes(t *testing.T) {
	r := func(ct string, nosniff bool) *netload.Response {
		h := http.Header{}
		if ct != "-" {
			h.Set("Content-Type", ct)
		}
		return &netload.Response{Status: 200, Header: h, NoSniff: nosniff}
	}
	for _, c := range []struct {
		ct, body string
	}{
		{"application/json", `[{"mail":"secret"}]`}, {"text/plain", `[{"mail":"secret"}]`}, {"-", ` [ "a" ]`},
		{"application/octet-stream", `{"mail":"secret"}`}, {"application/octet-stream", "%PDF-1.7 x"},
		{"application/x-unknown", `[1, 2]`},
	} {
		if !blockOpaque(r(c.ct, false), []byte(c.body)) {
			t.Errorf("%s %q not blocked", c.ct, c.body)
		}
	}
	mp4 := []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00")
	for _, nosniff := range []bool{false, true} {
		if blockOpaque(r("application/octet-stream", nosniff), mp4) {
			t.Errorf("octet-stream video blocked (nosniff %v)", nosniff)
		}
		if blockOpaque(r("font/woff2", nosniff), []byte("wOF2")) {
			t.Errorf("font blocked (nosniff %v)", nosniff)
		}
	}
	if blockOpaque(r("text/javascript", false), []byte(`["a","b"].forEach(f)`)) {
		t.Error("a script was sniffed")
	}
}

// A range from the start of an octet-stream response is sniffed; Ogg
// media ranges play. From agy's review.
func TestOctetStreamInitialRange(t *testing.T) {
	r := func(ct string) *netload.Response {
		return &netload.Response{Status: http.StatusPartialContent, Header: http.Header{"Content-Type": {ct}}}
	}
	if !blockOpaque(r("application/octet-stream"), []byte(`{"secret": 1}`)) {
		t.Error("initial octet-stream range of JSON readable")
	}
	if !needsSniff(r("application/octet-stream")) {
		t.Error("octet-stream range not sniffed")
	}
	if blockOpaque(r("application/ogg"), []byte("OggS\x00")) {
		t.Error("Ogg range blocked")
	}
}
