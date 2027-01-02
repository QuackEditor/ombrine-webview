//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"browser/engine"
	"browser/platform/helper"
)

// A tab moving between a tab process and an internal page (which runs
// in the browser) keeps its mute, and its speaker icon goes with the
// sound: an audible tab process's page that closes reports not audible.
func TestRemotePageInternalHandoffAudio(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<title>Web</title><p>hello</p>`))
	}))
	defer srv.Close()
	h := newKbdHarness(t, srv.URL+"/")
	var rp *remotePage
	h.waitFor("the page in a tab process", func(b *Browser) bool {
		p, ok := b.cur().page.(*remotePage)
		rp = p
		return ok && b.cur().title == "Web"
	})
	h.onUI(func(b *Browser) {
		rp.mu.Lock()
		gen := rp.tabGen
		rp.mu.Unlock()
		rp.audible(gen, true) // as its process reports sound
		b.toggleTabMute(b.cur())
	})
	h.waitFor("audible and muted", func(b *Browser) bool {
		return b.cur().x.audible && b.tabMuted(b.cur()) && rp.AudioMuted()
	})
	h.onUI(func(b *Browser) { b.cur().page.Navigate("about:settings") })
	h.waitFor("the internal page, not audible", func(b *Browser) bool {
		_, internal := b.cur().page.(*engine.Page)
		return internal && !b.cur().x.audible
	})
	h.waitFor("the internal page muted", func(b *Browser) bool {
		p, ok := b.cur().page.(*engine.Page)
		return ok && p.AudioMuted()
	})
	h.onUI(func(b *Browser) { b.cur().page.Navigate(srv.URL + "/") })
	h.waitFor("a new tab process, muted", func(b *Browser) bool {
		p, ok := b.cur().page.(*remotePage)
		return ok && p != rp && b.cur().title == "Web" && b.tabMuted(b.cur()) && p.AudioMuted()
	})
}
