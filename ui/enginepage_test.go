package ui

import (
	"testing"

	"browser/engine"
)

// Tab-process mode runs tabs in sandboxed processes, so tests that need the
// in-process engine page skip instead of panicking on a nil enginePage.
// Tab-process coverage comes from the targeted tabproc suites and
// BROWSER_TAB_PROCESS=1 -run selections.

// enginePageOrSkip returns the in-process engine page behind p, skipping the
// test when there is none. Call on the test goroutine only.
func enginePageOrSkip(t *testing.T, p Page) *engine.Page {
	t.Helper()
	return skipIfNoEnginePage(t, enginePage(p))
}

// skipIfNoEnginePage skips the test when p is nil (tab-process mode). Call
// on the test goroutine only.
func skipIfNoEnginePage(t *testing.T, p *engine.Page) *engine.Page {
	t.Helper()
	if p == nil {
		t.Skip("tab-process mode: no in-process engine page")
	}
	return p
}

// curEnginePageOrSkip returns the browser's current tab's in-process engine
// page, skipping the test in tab-process mode. Call on the test goroutine.
func curEnginePageOrSkip(t *testing.T, b *Browser) *engine.Page {
	t.Helper()
	ch := make(chan *engine.Page, 1)
	b.postUser(func() { ch <- enginePage(b.cur().page) })
	return skipIfNoEnginePage(t, <-ch)
}
