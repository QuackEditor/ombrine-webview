//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"browser/platform/helper"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRemoteTranslationProvider(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	pages := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html lang=fr><title>remote translation</title><p id=p>Bonjour</p><pre>do not translate</pre><input type=password value=secret><script>onload=()=>{setInterval(()=>{let s=getSelection(),r=document.createRange();r.selectNodeContents(document.getElementById('p'));s.removeAllRanges();s.addRange(r)},100)}</script>`))
	}))
	defer pages.Close()
	fm := &fakeModel{}
	for range 8 {
		fm.steps = append(fm.steps, xlFakeStep(t))
	}
	model := httptest.NewServer(fm)
	defer model.Close()
	h := startTabs(t, Config{TabProcesses: true}, false)
	assistSetup(t, h, model.URL)
	s := readAssistSettings(h.b.prof.Prefs())
	s.TranslateTo = "en"
	if e := writeAssistSettings(h.b.prof.Prefs(), s); e != nil {
		t.Fatal(e)
	}
	h.on(func() { h.b.setAssistOpen(false); h.b.userAction(h.b.cur()).Navigate(pages.URL) })
	h.waitFor("remote page loaded", func() bool { return h.b.cur().title == "remote translation" && !h.b.cur().loading })
	h.waitFor("remote language", func() bool { c := h.b.cur(); return c.xl != nil && c.xl.info.Lang == "fr" && c.xl.info.Loaded })
	var p Page
	h.on(func() { p = h.b.cur().page })
	if _, ok := p.(*remotePage); !ok {
		t.Fatal("test did not use a tab process")
	}
	if fm.xlCalls() != 0 {
		t.Fatal("text sent before translation requested")
	}
	h.on(func() { h.b.xlStart(h.b.cur(), false, nil, nil) })
	h.waitFor("remote translation", func() bool { r := h.b.cur().xl.run; return r != nil && !r.view().busy && r.view().done > 0 })
	selected := func() string {
		ch := make(chan string, 1)
		p.SelectedText(100, func(s string) { ch <- s })
		select {
		case s := <-ch:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("selection timeout")
			return ""
		}
	}
	translated := ""
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		translated = selected()
		if translated == "Hello" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if translated != "Hello" {
		t.Fatalf("translation not applied: %q", translated)
	}
	h.on(func() { h.b.xlShowOriginal(h.b.cur(), true) })
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if selected() == "Bonjour" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("original not restored")
}
