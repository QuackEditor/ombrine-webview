package whatwgurl

import (
	"strings"
	"testing"
)

const testWidgetID = "k3vqm7xdprtuwyzbcefghjn4a5"

func TestWidgetParse(t *testing.T) {
	lib := "s" + strings.Repeat("b", 32)
	ok := map[string]string{
		"app://" + testWidgetID + "/":                      "app://" + testWidgetID + "/",
		"app://" + testWidgetID:                            "app://" + testWidgetID,
		"APP://" + strings.ToUpper(testWidgetID) + "/a.js": "app://" + testWidgetID + "/a.js",
		"app://" + testWidgetID + "/img/x.png?v=1#top":     "app://" + testWidgetID + "/img/x.png?v=1#top",
		"app://" + testWidgetID + "/a/../b":                "app://" + testWidgetID + "/b",
		"app://" + testWidgetID + "/%41":                   "app://" + testWidgetID + "/%41",
		"app://" + testWidgetID + ":/":                     "app://" + testWidgetID + "/",
		"app://" + lib + "/index.html":                     "app://" + lib + "/index.html",
		// the URL Standard resolves encoded dot segments itself
		"app://" + testWidgetID + "/%2e%2e/x": "app://" + testWidgetID + "/x",
		"app://" + testWidgetID + "/a/%2E/x":  "app://" + testWidgetID + "/a/x",
	}
	for in, want := range ok {
		u, good := Parse(in, nil)
		if !good {
			t.Errorf("%q refused", in)
			continue
		}
		if got := u.String(); got != want {
			t.Errorf("%q parsed to %q, want %q", in, got, want)
		}
		if u.Origin() != "app://"+u.Host {
			t.Errorf("%q origin %q", in, u.Origin())
		}
		// the canonical form parses to itself
		if again, good := Parse(u.String(), nil); !good || again.String() != u.String() {
			t.Errorf("%q does not round-trip", u.String())
		}
	}
	bad := []string{
		"app:" + testWidgetID,                 // opaque path, no authority
		"app:/" + testWidgetID,                // no authority
		"app:///x",                            // empty host
		"app://" + testWidgetID + ":80/",      // port
		"app://u@" + testWidgetID + "/",       // userinfo
		"app://u:p@" + testWidgetID + "/",     // userinfo
		"app://%6b3vqm7xdprtuwyzbcefghjn4a5/", // percent-encoded host
		"app://" + testWidgetID + "./",        // trailing dot
		"app://" + testWidgetID + ".x/",       // dots
		"app://k3vqm7xdprtuwyzbcefghjn4a/",    // 25 characters
		"app://k3vqm7xdprtuwyzbcefghjn4a1/",   // not base32
		"app://k3vqm7xdprtuwyzbcefghjn4aé/",   // Unicode
		"app://" + testWidgetID + "\\x",       // backslash ends up in the host for a non-special URL
		"app://" + testWidgetID + "/a%2fb",    // encoded separator
		"app://" + testWidgetID + "/a%5Cb",    // encoded backslash
		"app://" + testWidgetID + "/a%00b",    // NUL
		"app://[::1]/",
		"app://127.0.0.1/",
	}
	for _, in := range bad {
		if u, good := Parse(in, nil); good {
			t.Errorf("%q accepted as %q", in, u.String())
		}
	}
}

func TestWidgetRelative(t *testing.T) {
	base, _ := Parse("app://"+testWidgetID+"/game/index.html", nil)
	for ref, want := range map[string]string{
		"sprite.png":     "app://" + testWidgetID + "/game/sprite.png",
		"../a.js":        "app://" + testWidgetID + "/a.js",
		"/b.css":         "app://" + testWidgetID + "/b.css",
		"?q":             "app://" + testWidgetID + "/game/index.html?q",
		"https://e.com/": "https://e.com/",
	} {
		u, ok := Parse(ref, base)
		if !ok || u.String() != want {
			t.Errorf("%q against the app: %v %v, want %q", ref, u, ok, want)
		}
	}
	if _, ok := Parse("x%2fy", base); ok {
		t.Error("encoded separator accepted relative to a widget")
	}
}

func TestWidgetSetters(t *testing.T) {
	fresh := func() *URL {
		u, ok := Parse("app://"+testWidgetID+"/a", nil)
		if !ok {
			t.Fatal("parse")
		}
		return u
	}
	want := "app://" + testWidgetID + "/a"
	for name, set := range map[string]func(u *URL){
		"bad host":     func(u *URL) { u.SetHost("example.com") },
		"bad hostname": func(u *URL) { u.SetHostname("x") },
		"port":         func(u *URL) { u.SetPort("8080") },
		"host:port":    func(u *URL) { u.SetHost(testWidgetID + ":81") },
		"username":     func(u *URL) { u.SetUsername("me") },
		"password":     func(u *URL) { u.SetPassword("pw") },
		"path sep":     func(u *URL) { u.SetPathname("/a%2fb") },
	} {
		u := fresh()
		set(u)
		if u.String() != want {
			t.Errorf("%s: setter left %q", name, u.String())
		}
	}
	u := fresh()
	u.SetHost(strings.ToUpper("s" + strings.Repeat("c", 32)))
	if u.Host != "s"+strings.Repeat("c", 32) {
		t.Errorf("host setter gave %q", u.Host)
	}
	u = fresh()
	u.SetPathname("/b/c.html")
	u.SetSearch("x=1", nil)
	u.SetHash("h")
	if u.String() != "app://"+testWidgetID+"/b/c.html?x=1#h" {
		t.Errorf("setters gave %q", u.String())
	}
	// another non-special scheme can't be turned into a bad widget URL
	o, _ := Parse("foo://example.com/", nil)
	o.SetProtocol("app")
	if o.Scheme != "foo" {
		t.Errorf("protocol setter made %q", o.String())
	}
	o, _ = Parse("foo://"+testWidgetID+"/", nil)
	o.SetProtocol("app")
	if o.String() != "app://"+testWidgetID+"/" {
		t.Errorf("protocol setter made %q", o.String())
	}
}

func TestWidgetBlobAndNetURL(t *testing.T) {
	b, ok := Parse("blob:app://"+testWidgetID+"/0b0e6c4e-6d8c-4a39-9d33-0a0d1a3b9f00", nil)
	if !ok {
		t.Fatal("blob parse")
	}
	inner := b.BlobInner()
	if inner == nil || inner.Origin() != "app://"+testWidgetID {
		t.Fatalf("blob inner %v", inner)
	}
	if b.Origin() != "app://"+testWidgetID {
		t.Fatal(b.Origin())
	}
	if bad, ok := Parse("blob:app://nothex/x", nil); ok && bad.BlobInner() != nil {
		t.Fatal("blob of a bad widget URL has an inner origin")
	}
	u, _ := Parse("app://"+testWidgetID+"/dir/a b.png?q=1", nil)
	n := u.NetURL()
	if n.Scheme != "app" || n.Host != testWidgetID || n.String() != u.String() {
		t.Fatalf("net/url form %q host %q", n.String(), n.Host)
	}
	if back, ok := ParseNetURL(nil, n.String()); !ok || back.String() != n.String() {
		t.Fatalf("net/url round trip %v", back)
	}
}

// Characters net/url would escape (and so turn the URL opaque) are
// refused in widget paths: every layer must read a widget URL the same.
func TestWidgetPathCharset(t *testing.T) {
	const id = "app://k3vqm7xdprtuwyzbcefghjn4a5"
	for _, bad := range []string{"/a\\b", "/a|b", "/a%zz", "/a%4", "/a[b]"} {
		if _, ok := Parse(id+bad, nil); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	// '^' is percent-encoded by the parser: canonical, accepted
	for _, good := range []string{"/a^b", "/a/b.js", "/a%20b.png", "/(1)!$&'*+,;=:@~", "/%E2%9C%93.txt"} {
		u, ok := Parse(id+good, nil)
		if !ok {
			t.Errorf("%q refused", good)
			continue
		}
		if n := u.NetURL(); n.Opaque != "" || n.Host != u.Host {
			t.Errorf("%q: net/url opaque %q", good, n.Opaque)
		}
	}
}
