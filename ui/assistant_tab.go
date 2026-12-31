package ui

import (
	"browser/assistant"
	"browser/internal/i18n"
)

// A chat tab owns a view and draft, not the saved conversation. The
// underlying page is blank; no transcript is put into a URL or page DOM.
func (b *Browser) openAITab(saved *assistant.SavedChat) *tab {
	private := b.curPrivate() || b.privateWindow() || b.cfg.Private
	if private && saved != nil {
		return nil
	}
	if saved != nil {
		for i, t := range b.tabs {
			if t.ai != nil && !b.isTabPrivate(t) && t.ai.savedID() == saved.ID {
				b.switchTab(i)
				b.setAssistOpen(true)
				return t
			}
		}
	}
	var t *tab
	if private && b.canOpenPrivateTabs() {
		b.withPrivateTab(func() { t = b.newTab("") })
	} else {
		t = b.newTab("")
	}
	if t == nil {
		return nil
	}
	if private && !b.isTabPrivate(t) {
		b.closeTab(b.tabIndex(t))
		return nil
	}
	t.ai = &assistWin{dedicated: true, focus: true}
	t.title = i18n.T("assistant_tab.title", "AI chat")
	t.url = "about:blank"
	t.page.Navigate(t.url)
	b.syncAssistSession()
	b.blurAddress()
	b.setAssistOpen(true)
	if saved != nil {
		b.assistOpenSaved(*saved)
	}
	return t
}

func (as *assistWin) savedID() string {
	as.mu.Lock()
	defer as.mu.Unlock()
	return as.chatID
}

func (b *Browser) openAIHistory() {
	if b.curPrivate() || b.cfg.Private || b.privateWindow() {
		return
	}
	b.setAssistOpen(true)
	b.as.histOpenInTab = true
	if b.assistHistoryOffered() && !b.as.history {
		b.toggleAssistHistory()
		b.as.dirty = true
	}
}

func (b *Browser) aiTabMenu(act func(func()) func()) []popItem {
	items := []popItem{{kind: itemAction, id: "new-ai-tab", label: i18n.T("assistant_tab.new", "New AI tab"), act: act(func() { b.openAITab(nil) })}}
	if b.assistHistoryOffered() {
		items = append(items, popItem{kind: itemAction, id: "ai-history", label: i18n.T("assistant_tab.history", "AI history"), act: act(b.openAIHistory)})
	}
	return append(b.appDraftMenu(act), items...)
}
