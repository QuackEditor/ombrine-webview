package broker

import (
	"net/http"
	"strings"
	"testing"

	"browser/netload"
)

// document.cookie through the broker: scoped from the browser's records
// (the document, its ancestors, its top-level document), never with
// HttpOnly cookies, never for an opaque or unknown document, and with
// the tab's URL used only for a path within the record's origin.
func TestDocumentCookie(t *testing.T) {
	d := NewDocs()
	l := netload.NewLoader()
	jar := netload.NewCookieJar()
	l.Jar = jar
	n := NewNet(d, l)
	shop := mustURL("https://shop.example/s?k=x")
	top, _ := d.add(Doc{URL: shop, Origin: "https://shop.example"})
	same, _ := d.add(Doc{URL: mustURL("https://cdn.shop.example/f"), Origin: "https://cdn.shop.example", Parent: top})
	ad, _ := d.add(Doc{URL: mustURL("https://ads.example/f"), Origin: "https://ads.example", Parent: top})
	inAd, _ := d.add(Doc{URL: mustURL("https://www.shop.example/g"), Origin: "https://www.shop.example", Parent: ad})
	sandboxed, _ := d.add(Doc{URL: mustURL("https://shop.example/x"), Origin: "https://shop.example", Parent: top, Sandbox: true})
	plain, _ := d.add(Doc{URL: mustURL("http://plain.example/"), Origin: "http://plain.example"})
	fileDoc, _ := d.add(Doc{URL: mustURL("file:///tmp/a.html"), Origin: "file://"})

	jar.SetCookiesFromResponse(shop, []*http.Cookie{
		{Name: "sess", Value: "secret", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode},
		{Name: "lax", Value: "1", Domain: "shop.example", Path: "/", SameSite: http.SameSiteLaxMode},
	}, netload.CookieContext{SiteForCookies: shop, TopLevelNav: true})

	if got := n.DocumentCookie(top, shop.String()); got != "lax=1" {
		t.Errorf("top-level: %q", got)
	}
	n.SetDocumentCookie(top, shop.String(), "aws-waf-token=abc; Path=/; Secure")
	if got := n.DocumentCookie(top, shop.String()); !strings.Contains(got, "aws-waf-token=abc") || strings.Contains(got, "secret") {
		t.Errorf("after a write: %q", got)
	}
	// the browser's own requests carry what the script set
	if h := jar.CookieHeader(shop, netload.CookieContext{SiteForCookies: shop, TopLevelNav: true}); !strings.Contains(h, "aws-waf-token=abc") || !strings.Contains(h, "sess=secret") {
		t.Errorf("request cookies: %q", h)
	}
	// a script never replaces an HttpOnly cookie
	n.SetDocumentCookie(top, shop.String(), "sess=forged; Path=/; Secure")
	if h := jar.CookieHeader(shop, netload.CookieContext{SiteForCookies: shop, TopLevelNav: true}); strings.Contains(h, "forged") {
		t.Errorf("HttpOnly cookie replaced: %q", h)
	}
	// pushState: a path of the record's origin; another origin is ignored
	n.SetDocumentCookie(top, "https://shop.example/a/b", "deep=1; Path=/a")
	if got := n.DocumentCookie(top, "https://shop.example/a/c"); !strings.Contains(got, "deep=1") {
		t.Errorf("pushState path: %q", got)
	}
	if got := n.DocumentCookie(top, shop.String()); strings.Contains(got, "deep=1") {
		t.Errorf("a Path=/a cookie at /s: %q", got)
	}
	n.SetDocumentCookie(top, "https://bank.example/", "evil=1; Path=/")
	if h := jar.CookieHeader(mustURL("https://bank.example/"), netload.CookieContext{}); h != "" {
		t.Errorf("a claimed URL of another origin: %q", h)
	}
	if got := n.DocumentCookie(top, "https://bank.example/a"); !strings.Contains(got, "lax=1") {
		t.Errorf("a claimed URL of another origin should fall back to the record's: %q", got)
	}
	// same-site frame sees Lax; a cross-site ancestor hides it
	if got := n.DocumentCookie(same, ""); !strings.Contains(got, "lax=1") {
		t.Errorf("same-site frame: %q", got)
	}
	if got := n.DocumentCookie(inAd, ""); strings.Contains(got, "lax=1") {
		t.Errorf("under a cross-site frame, a Lax cookie: %q", got)
	}
	// no cookies for opaque, unknown, file: documents, or without a jar
	for name, id := range map[string]DocID{"sandboxed": sandboxed, "unknown": ^DocID(0), "zero": 0, "file": fileDoc} {
		n.SetDocumentCookie(id, "", "x=1")
		if got := n.DocumentCookie(id, ""); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	n.SetDocumentCookie(plain, "", "p=1")
	if got := n.DocumentCookie(plain, ""); got != "p=1" {
		t.Errorf("http: %q", got)
	}
	if got := NewNet(d, netload.NewLoader()).DocumentCookie(top, ""); got != "" {
		t.Errorf("no jar: %q", got)
	}
	if got := n.DocumentCookie(top, strings.Repeat("a", 20000)); got != "" {
		t.Errorf("an oversized URL: %q", got)
	}
}
