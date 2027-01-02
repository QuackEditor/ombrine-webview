package engine

// SelectedText calls fn with the current selection of the page's
// keyboard-focused document: the selected part of the focused text field
// (never of a password field), else the selected page content; "" when
// nothing is selected or the page is closed. The text is cut at max
// bytes (on a rune boundary). fn runs on the page goroutine (the AI
// assistant's "Explain selection").
func (p *Page) SelectedText(max int, fn func(string)) { p.SelectedTextForDocument(0, max, fn) }

// SelectedTextForDocument refuses a selection from a document not yet installed
// (or already replaced) in an isolated page.
func (p *Page) SelectedTextForDocument(client uint64, max int, fn func(string)) {
	if fn == nil {
		return
	}
	if !p.post("user-interaction", func() {
		if client != 0 && (p.cur == nil || p.cur.client != client) {
			fn("")
			return
		}
		s := p.selectionText()
		if max > 0 && len(s) > max {
			cut := max
			for cut > 0 && s[cut]&0xC0 == 0x80 {
				cut--
			}
			s = s[:cut]
		}
		fn(s)
	}) {
		fn("")
	}
}
