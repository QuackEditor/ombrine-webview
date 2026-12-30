package ui

import (
	"testing"

	"browser/internal/i18n"
)

// about:zombo, typed in the address bar, opens the easter egg page.
func TestAboutZomboOpens(t *testing.T) {
	old := i18n.Current()
	t.Cleanup(func() { i18n.SetLanguage(old) })
	i18n.SetLanguage(i18n.English)
	h := newKbdHarness(t, "about:blank")
	h.onUI(func(b *Browser) { b.navigateInput(b.cur(), "about:zombo") })
	h.waitFor("the page", func(b *Browser) bool { return b.cur().title == "Anything is possible" })
}
