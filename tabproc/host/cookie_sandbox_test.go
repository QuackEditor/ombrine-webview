//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package host

import (
	"image"
	"net/http"
	"net/http/httptest"
	"testing"

	"browser/netload"
	"browser/tabproc/proto"
)

// document.cookie in a tab process works on the browser's jar, as a
// bot challenge uses it: the page sets a token from script and reloads,
// and the browser's request carries it. HttpOnly cookies stay hidden
// from the page and a script cannot replace them.
func TestTabDocumentCookie(t *testing.T) {
	skipUnavailable(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, err := r.Cookie("token"); err == nil && c.Value == "ok" {
			s, _ := r.Cookie("sess")
			if s == nil || s.Value != "secret" {
				w.Write([]byte(`<title>session lost</title>`))
				return
			}
			w.Write([]byte(`<title>passed</title><script>document.title = "passed " + document.cookie;</script>`))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sess", Value: "secret", Path: "/", HttpOnly: true})
		w.Write([]byte(`<title>challenge</title><script>
if (document.cookie.includes("sess")) {
  document.title = "leak";
} else {
  document.cookie = "sess=forged; path=/";
  document.cookie = "token=ok; path=/";
  if (document.cookie.includes("token=ok")) location.reload(); else document.title = "not stored";
}
</script>`))
	}))
	defer srv.Close()
	l := netload.NewLoader()
	l.Jar = netload.NewCookieJar()
	w := newWatcher()
	tab, err := Start(Options{W: 320, H: 240, Scripting: true, Loader: l, OnFrame: w.onFrame, OnState: w.onState})
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close()
	if err := tab.Navigate(srv.URL + "/"); err != nil {
		t.Fatal(err)
	}
	var title string
	w.until(t, "the challenge passed", func(st proto.State, _ *image.RGBA) bool {
		title = st.Title
		switch st.Title {
		case "leak", "not stored", "session lost":
			t.Fatalf("title %q", st.Title)
		}
		return len(st.Title) > len("passed") && st.Title[:6] == "passed"
	})
	if title != "passed token=ok" {
		t.Errorf("document.cookie after the reload: %q", title)
	}
}
