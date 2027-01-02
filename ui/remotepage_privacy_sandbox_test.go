//go:build linux || (windows && !nogpu) || (darwin && !ios && !nogpu)

package ui

import (
	"browser/contentblock"
	"browser/platform/helper"
	"browser/profile"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Exercise the actual browser JS bar, including its temporary override and its
// saved site choice, against the sandboxed implementation of ui.Page.
func TestRemotePrivacyJSBar(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	t.Run("temporary", TestJSBarJustThisTime)
	t.Run("saved", TestJSBarAllowForSite)
	t.Run("disabled", TestJSBarSettingOff)
}

func TestRemotePrivacyShield(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	t.Setenv("BROWSER_TAB_PROCESS", "1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>shield</title><img src="/ad.png"><div class="ad">advert</div>`))
	}))
	defer srv.Close()
	prof := profile.OpenInMemory()
	defer prof.Close()
	pol := contentblock.PolicyFromPrefs(prof.Prefs())
	svc := contentblock.New(contentblock.Options{Rules: "/ad.png$image\n127.0.0.1##.ad", Policy: &pol})
	defer svc.Close()
	win := newFancy(900, 560, 1)
	b, done := startMenuUI(t, Config{Window: win, Home: srv.URL + "/", Profile: prof, Scripting: true, Quiet: true, ContentBlock: svc})
	defer quitUI(t, win, done)
	state := func(want int, on bool) bool {
		var ok bool
		onUI(t, b, func() {
			if p := b.cur().page; p != nil {
				n, en, active := p.ContentBlocking()
				ok = n == want && en == on && active && p.ContentBlockLogID() != 0
			}
		})
		return ok
	}
	waitUntil(t, "remote shield count", func() bool { return state(1, true) })
	onUI(t, b, func() {
		if _, ok := b.cur().page.(*remotePage); !ok {
			t.Error("not remote")
		}
		b.openPopup(popupShield, false)
		ids := map[string]bool{}
		for _, it := range b.popupItems() {
			ids[it.id] = true
		}
		for _, id := range []string{"cb", "cbpick", "cbzap", "cblog"} {
			if !ids[id] {
				t.Errorf("missing shield control %s", id)
			}
		}
		b.setSiteToggle("cb", false, prof.Prefs().Get().ContentBlocking)
	})
	waitUntil(t, "remote site disabled", func() bool { return state(0, false) })
	onUI(t, b, func() { b.setSiteToggle("cb", true, prof.Prefs().Get().ContentBlocking) })
	waitUntil(t, "remote site enabled", func() bool { return state(1, true) })
	svc.Pause(0)
	onUI(t, b, func() { b.reloadTab(b.cur()) })
	waitUntil(t, "remote paused", func() bool { return state(0, false) })
}
