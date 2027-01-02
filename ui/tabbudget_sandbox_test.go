//go:build linux

package ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"browser/platform/helper"
)

// TestTabBudgetDiscardsOldest: past the tab process budget, the least
// recently used background tab is discarded (OS-measured memory), never
// the current one.
func TestTabBudgetDiscardsOldest(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>page %s</title><p>hello`, r.URL.Path)
	}))
	defer srv.Close()
	oldFn, oldEvery, oldCool := tabBudgetFn, tabBudgetEvery, tabBudgetCooldown
	var budget atomic.Int64
	budget.Store(1 << 40)
	tabBudgetFn = budget.Load
	tabBudgetEvery, tabBudgetCooldown = 50*time.Millisecond, time.Hour
	defer func() { tabBudgetFn, tabBudgetEvery, tabBudgetCooldown = oldFn, oldEvery, oldCool }()

	h := startTabs(t, Config{TabProcesses: true}, false)
	var first, second *tab
	h.on(func() { h.b.userAction(h.b.cur()).Navigate(srv.URL + "/a"); first = h.b.cur() })
	h.waitFor("first page", func() bool { return first.title == "page /a" && !first.loading })
	h.on(func() { second = h.b.newTab(srv.URL + "/b") })
	h.waitFor("second page", func() bool { return second.title == "page /b" && !second.loading })
	h.on(func() { h.b.newTab(srv.URL + "/c") })
	h.waitFor("third page", func() bool { c := h.b.cur(); return c.title == "page /c" && !c.loading })
	var remote bool
	h.on(func() { _, remote = h.b.cur().page.(*remotePage) })
	if !remote {
		t.Fatal("test did not use tab processes")
	}
	time.Sleep(300 * time.Millisecond)
	h.on(func() {
		if first.x.disc != nil || second.x.disc != nil {
			t.Error("discarded under the budget")
		}
	})
	h.on(func() { first.x.lastActive = time.Now().Add(-time.Hour) }) // the oldest
	budget.Store(1)
	h.waitFor("oldest discarded", func() bool { return first.x.disc != nil })
	time.Sleep(300 * time.Millisecond) // cooldown: only one discard
	h.on(func() {
		if second.x.disc != nil || h.b.cur().x.disc != nil {
			t.Error("more than the oldest tab discarded")
		}
	})
}
