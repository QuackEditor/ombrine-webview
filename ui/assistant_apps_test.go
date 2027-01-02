package ui

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"browser/assistant"
	"browser/profile"
	"browser/profile/widgets"
)

func TestAppDraftRevisions(t *testing.T) {
	s := widgets.OpenMemory()
	defer s.Close()
	d := appDraft{html: "<html>first</html>", name: "Counter"}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	if d.id == "" || d.base == nil || !d.saved {
		t.Fatal("missing saved revision")
	}
	if err := d.save(s); err == nil {
		t.Fatal("duplicate save")
	}
	next := appDraft{html: "<html>second</html>", id: d.id, base: d.base}
	stale := next
	if err := next.save(s); err != nil {
		t.Fatal(err)
	}
	if err := stale.save(s); err == nil {
		t.Fatal("stale edit accepted")
	}
	if len(s.List()) != 1 {
		t.Fatal("update created a second app")
	}
	if _, err := s.Undo(d.id); err != nil {
		t.Fatal(err)
	}
	if src, err := s.ReadFile(d.id, "index.html"); err != nil || string(src) != d.html {
		t.Fatal("undo", string(src), err)
	}
	if err := stale.save(s); err == nil {
		t.Fatal("undo revived stale editor")
	}
}

func TestAssistantDraftPreviewAndSave(t *testing.T) {
	t.Run("in-process", func(t *testing.T) {
		t.Setenv("BROWSER_TAB_PROCESS", "0")
		testAssistantDraftPreviewAndSave(t, false)
	})
	t.Run("tab-process", func(t *testing.T) {
		skipNoTabProcess(t)
		t.Setenv("BROWSER_TAB_PROCESS", "1")
		testAssistantDraftPreviewAndSave(t, true)
	})
}

func testAssistantDraftPreviewAndSave(t *testing.T, remote bool) {
	h := startTabs(t, Config{}, false)
	b := h.b
	var chat *tab
	run := func(title string) {
		t.Helper()
		ts := assistant.NewToolSet()
		b.addHTMLPreviewTool(ts, runParams{as: chat.ai})
		tool := ts.Get("open_html_preview")
		args, _ := json.Marshal(map[string]string{"html": "<!doctype html><html><title>" + title + "</title></html>", "name": "Counter"})
		if _, err := tool.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		if _, err := tool.Run(context.Background(), args); err == nil {
			t.Fatal("duplicate tool call")
		}
	}
	action := func(id string) {
		t.Helper()
		h.on(func() {
			for _, it := range b.menuItems() {
				if it.id == id {
					it.act()
					return
				}
			}
			t.Errorf("no action %s", id)
		})
	}
	action("new-ai-tab")
	h.on(func() { chat = b.cur() })
	if chat == nil || chat.ai == nil {
		t.Fatal("missing AI tab")
	}
	run("First")
	action("back-ai")
	run("Second")
	h.on(func() {
		n := 0
		for _, tab := range b.tabs {
			if tab.htmlPreview {
				n++
			}
		}
		if n != 1 {
			t.Errorf("got %d previews", n)
		}
	})
	h.waitFor("rendered preview", func() bool { return len(previewThumbnail(b.cur())) > 0 })
	action("save-app")
	h.waitFor("saved app", func() bool { return b.cur().title == "Second" && pageWidget(b.cur().url) != "" })
	var original *tab
	var addr string
	h.on(func() {
		original = b.cur()
		addr = original.url
		if rp, ok := original.page.(*remotePage); ok != remote || ok && rp.widget != pageWidget(addr) {
			t.Errorf("unexpected app process for %s", addr)
		}
	})
	store, err := b.prof.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	if data := store.Thumbnail(pageWidget(addr)); len(data) == 0 || len(data) > widgets.MaxThumbnail {
		t.Fatal("missing or oversized thumbnail")
	}
	area := b.prof.LocalStorage(pageWidget(addr).Origin())
	if err := area.Set("count", "1"); err != nil {
		t.Fatal(err)
	}
	action("edit-app")
	h.on(func() {
		chat = b.cur()
		if chat.ai == nil || chat.ai.draft == nil || !strings.Contains(chat.ai.draft.html, "Second") {
			t.Error("wrong editing context")
		}
	})
	run("Third")
	action("save-app")
	h.waitFor("updated app", func() bool { return b.cur() == original && b.cur().title == "Third" && b.cur().url == addr })
	store, err = b.prof.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Undo(pageWidget(addr)); err != nil {
		t.Fatal(err)
	}
	h.waitFor("undo in original tab", func() bool {
		return b.cur() == original && b.cur().title == "Second" && b.cur().url == addr
	})
	if value, ok := area.Get("count"); !ok || value != "1" {
		t.Fatal("app data lost across edit and undo")
	}
}

func TestAppDraftPrivatePreview(t *testing.T) {
	h := startTabs(t, Config{Private: true}, false)
	h.on(func() {
		b := h.b
		if err := b.openAssistantPreview("<html>private</html>"); err != nil {
			t.Error(err)
			return
		}
		b.cur().draft = &appDraft{name: "Test", html: "<html>private</html>"}
		for _, it := range b.appDraftMenu(func(f func()) func() { return f }) {
			if it.id == "save-app" {
				t.Error("private save offered")
			}
		}
		b.saveAppDraft(b.cur(), b.cur().draft)
		if b.cur().draft.saved {
			t.Error("private preview persisted")
		}
	})
}

// Exercise the editor against a reopened disk profile. The script reads
// the stored value at startup so the test observes what the app sees.
func TestAssistantAppRestart(t *testing.T) {
	for _, mode := range []string{"0", "1"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "1" {
				skipNoTabProcess(t)
			}
			t.Setenv("BROWSER_TAB_PROCESS", mode)
			dir := t.TempDir()
			open := func() *profile.Profile {
				p, err := profile.Open(profile.Options{Dir: dir, CacheBytes: -1})
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			// Copy a one-time seed into IndexedDB. A fresh database after an
			// edit would have no seed and could not reproduce the title.
			const readState = `
const db = indexedDB.open("state", 1);
db.onupgradeneeded = () => {
  db.result.createObjectStore("scores").put(localStorage.getItem("seed"), "best");
  localStorage.removeItem("seed");
};
db.onsuccess = () => {
  const read = db.result.transaction("scores").objectStore("scores").get("best");
  read.onsuccess = () => {
    document.title = version + localStorage.getItem("value") + " " + read.result;
    db.result.close();
  };
};
</script></html>`
			const first = `<html><script>const version = "First ";` + readState
			const second = `<html><script>const version = "Second ";` + readState
			p := open()
			s, err := p.Widgets()
			if err != nil {
				t.Fatal(err)
			}
			draft := appDraft{html: first, name: "Example"}
			if err := draft.save(s); err != nil {
				t.Fatal(err)
			}
			origin := draft.id.Origin()
			if err := p.LocalStorage(origin).Set("seed", "saved-score"); err != nil {
				t.Fatal(err)
			}
			if err := p.LocalStorage(origin).Set("value", "device-only"); err != nil {
				t.Fatal(err)
			}
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}

			reply := func(body string) string {
				if !strings.Contains(body, "First ") || !strings.Contains(body, "untrusted-page-content") || strings.Contains(body, "device-only") || strings.Contains(body, "saved-score") {
					t.Error("wrong source or profile data in edit request")
				}
				args, _ := json.Marshal(map[string]string{"html": second})
				return fakeToolCall("edit", "open_html_preview", string(args))
			}
			done := func(string) string { return fakeText("Done") }
			fm := &fakeModel{steps: []func(string) string{reply, done, reply, done}}
			model := httptest.NewServer(fm)
			defer model.Close()
			launch := func() (*tabsHarness, *profile.Profile) {
				p := open()
				t.Cleanup(func() {
					if err := p.Close(); err != nil {
						t.Error(err)
					}
				})
				return startTabs(t, Config{Profile: p, Home: origin + "/"}, false), p
			}
			h, p := launch()
			action := func(id string) {
				t.Helper()
				h.on(func() {
					for _, it := range h.b.menuItems() {
						if it.id == id {
							it.act()
							return
						}
					}
					t.Errorf("no action %s", id)
				})
			}
			title := func(want string) {
				t.Helper()
				h.waitFor(want, func() bool { return h.b.cur().title == want && pageWidget(h.b.cur().url) == draft.id })
			}
			title("First device-only saved-score")
			assistSetup(t, h, model.URL)
			action("edit-app")
			var as *assistWin
			h.on(func() {
				as = h.b.as
				// A user replaces a failed first message instead of pressing Retry.
				as.conv = &assistant.Conversation{Messages: []assistant.Message{assistant.TextMessage(assistant.RoleUser, "failed request")}}
				h.b.assistSend(assistReq{kind: reqPlain, q: "Change the title", shown: "Change the title"})
			})
			h.waitFor("preview approval", func() bool { return as.confirm != nil })
			h.on(func() {
				if h.b.cur().ai != as || as.draft == nil || as.draft.html != first {
					t.Error("editor changed before approval")
				}
				h.b.answerConfirmNow(false)
			})
			h.waitFor("declined turn", func() bool {
				as.mu.Lock()
				defer as.mu.Unlock()
				return !as.running
			})
			h.on(func() {
				for _, tab := range h.b.tabs {
					if tab.htmlPreview {
						t.Error("declined preview opened")
					}
				}
				h.b.assistSend(assistReq{kind: reqPlain, q: "Try again", shown: "Try again"})
			})
			h.waitFor("second preview approval", func() bool { return as.confirm != nil })
			h.on(func() { h.b.answerConfirmNow(true) })
			h.waitFor("revised preview", func() bool {
				as.mu.Lock()
				defer as.mu.Unlock()
				return !as.running && h.b.cur().htmlPreview
			})
			fm.mu.Lock()
			for _, body := range fm.bodies {
				if strings.Contains(body, "device-only") || strings.Contains(body, "saved-score") {
					t.Error("provider received stored app values")
				}
			}
			fm.mu.Unlock()
			action("save-app")
			title("Second device-only saved-score")
			h.stop()
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}

			h, p = launch()
			title("Second device-only saved-score")
			action("edit-app")
			h.on(func() {
				if d := h.b.as.draft; d == nil || d.html != second || d.id != draft.id {
					t.Error("editor did not reopen latest revision")
				}
				h.b.closeTab(h.b.tabIndex(h.b.cur()))
			})
			s, err = p.Widgets()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Undo(draft.id); err != nil {
				t.Fatal(err)
			}
			title("First device-only saved-score")
		})
	}
}

// A session is resumed from the transcript and the current installation,
// even when version history has since changed the code.
func TestAppDevelopmentSession(t *testing.T) {
	dir := t.TempDir()
	const first = `<html><title>First build</title><body>original-source</body></html>`
	const second = `<html><title>Second build</title><body>revised-source</body></html>`
	reply := func(src string) func(string) string {
		return func(body string) string {
			if src == second && (!strings.Contains(body, "Make a sample") || !strings.Contains(body, "original-source") || strings.Contains(body, "private-state")) {
				t.Error("wrong transcript, source or app data in resumed request")
			}
			args, _ := json.Marshal(map[string]string{"html": src, "name": "Example"})
			return fakeToolCall("preview", "open_html_preview", string(args))
		}
	}
	done := func(string) string { return fakeText("Sample ready") }
	model := httptest.NewServer(&fakeModel{steps: []func(string) string{reply(first), done, reply(second), done}})
	defer model.Close()
	var addr, chatID string
	for phase := 0; phase < 3; phase++ {
		func() {
			p, err := profile.Open(profile.Options{Dir: dir, CacheBytes: -1})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := p.Close(); err != nil {
					t.Error(err)
				}
			}()
			if phase == 0 {
				settings := assistant.Settings{Providers: []assistant.ProviderConfig{{ID: "custom", Preset: "custom", Name: "Test", API: assistant.APIOpenAI, BaseURL: model.URL + "/v1", Models: []string{"test"}}}, DefaultProvider: "custom", SaveChats: true}
				if err := writeAssistSettings(p.Prefs(), settings); err != nil {
					t.Fatal(err)
				}
			}
			h := startTabs(t, Config{Profile: p, Home: addr}, false)
			defer h.stop()
			b := h.b
			action := func(id string) {
				t.Helper()
				h.on(func() {
					for _, it := range b.menuItems() {
						if it.id == id {
							it.act()
							return
						}
					}
					t.Errorf("no action %s", id)
				})
			}
			s, err := p.Widgets()
			if err != nil {
				t.Fatal(err)
			}
			var cs *assistant.ChatStore
			h.on(func() { cs = b.assistApp().chatStore() })
			q, want := "Make a sample", "First build"
			switch phase {
			case 0:
				action("new-ai-tab")
			case 1:
				h.waitFor("first installation", func() bool { return b.cur().title == "First build" })
				action("edit-app")
				h.on(func() {
					if b.as.savedID() != chatID || b.as.draft == nil || b.as.draft.html != first || b.as.draft.sourceAt == 0 {
						t.Error("could not resume the saved editor")
					}
				})
				q, want = "Change the title", "Second build"
			case 2:
				h.waitFor("second installation", func() bool { return b.cur().title == "Second build" })
				id := pageWidget(addr)
				history, err := s.History(id)
				if err != nil || len(history) != 2 {
					t.Fatal("missing checkpoint", history, err)
				}
				if _, err := s.Restore(id, history[0].Rev, history[1].Rev); err != nil {
					t.Fatal(err)
				}
				h.waitFor("restored app", func() bool { return b.cur().title == "First build" })
				c, ok := cs.Get(chatID)
				if !ok {
					t.Fatal("missing saved chat")
				}
				h.on(func() {
					b.openAITab(&c)
					if b.as.draft == nil || b.as.draft.html != first || b.as.draft.id != id || b.assistYolo() {
						t.Error("history resumed old source or approvals")
					}
					b.closeTab(b.tabIndex(b.cur()))
				})
				if _, err := s.Undo(id); err != nil {
					t.Fatal(err)
				}
				h.waitFor("undo restore", func() bool { return b.cur().title == "Second build" })
				if v, _ := p.LocalStorage(id.Origin()).Get("value"); v != "private-state" {
					t.Fatal("restore lost data")
				}
				settings := readAssistSettings(p.Prefs())
				settings.SaveChats = false
				if err := writeAssistSettings(p.Prefs(), settings); err != nil {
					t.Fatal(err)
				}
				action("edit-app")
				h.on(func() {
					if b.as.savedID() != "" || b.as.draft == nil || b.as.draft.html != second {
						t.Error("saving disabled should start a fresh chat")
					}
				})
				if err := cs.Delete(chatID); err != nil {
					t.Fatal(err)
				}
				if _, ok := cs.AppChat(id, ""); ok {
					t.Fatal("deleted chat remained linked")
				}
				return
			}
			var as *assistWin
			h.on(func() { as = b.as; b.assistSend(assistReq{kind: reqPlain, q: q, shown: q}) })
			h.waitFor("preview approval", func() bool { return as.confirm != nil })
			h.on(func() { b.answerConfirmNow(true) })
			h.waitFor("draft ready", func() bool { as.mu.Lock(); defer as.mu.Unlock(); return !as.running && b.cur().htmlPreview })
			action("save-app")
			h.waitFor("saved version", func() bool { return b.cur().title == want && pageWidget(b.cur().url) != "" })
			if phase == 0 {
				h.on(func() { addr = b.cur().url })
				chatID = as.savedID()
				if err := p.LocalStorage(pageWidget(addr).Origin()).Set("value", "private-state"); err != nil {
					t.Fatal(err)
				}
			}
			c, ok := cs.AppChat(pageWidget(addr), "")
			if !ok || c.ID != chatID || cs.Count() != 1 || len(s.List()) != 1 {
				t.Fatal("app and chat did not stay linked")
			}
			if _, ok := cs.AppChat(pageWidget(addr), "different"); ok {
				t.Fatal("wrong container")
			}
		}()
	}
}

// Importing does not grant the editor access to an installation. The
// explicit copy action starts an independent history and storage origin.
func TestImportedAppEditableCopy(t *testing.T) {
	p := profile.OpenInMemory()
	defer p.Close()
	s, err := p.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	const first = "<html><title>Original</title></html>"
	const second = "<html><title>Revised</title></html>"
	w, err := s.Create("Example", widgets.Offline, nil, widgets.Imported)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte(first)}}); err != nil {
		t.Fatal(err)
	}
	area := p.LocalStorage(w.ID.Origin())
	if err := area.Set("private", "original-only"); err != nil {
		t.Fatal(err)
	}
	h := startTabs(t, Config{Profile: p, Home: w.ID.Origin() + "/"}, false)
	defer h.stop()
	b := h.b
	h.waitFor("imported app", func() bool { return b.cur().title == "Original" })
	action := func(key string) {
		t.Helper()
		h.on(func() {
			for _, it := range b.menuItems() {
				if it.id == key {
					it.act()
					return
				}
			}
			t.Errorf("missing %s", key)
		})
	}
	fm := &fakeModel{steps: []func(string) string{func(body string) string {
		if !strings.Contains(body, "Original") || strings.Contains(body, "original-only") {
			t.Error("wrong editor context")
		}
		args, _ := json.Marshal(map[string]string{"html": second})
		return fakeToolCall("edit", "open_html_preview", string(args))
	}, func(string) string { return fakeText("Done") }}}
	server := httptest.NewServer(fm)
	defer server.Close()
	assistSetup(t, h, server.URL)
	h.on(func() {
		if _, err := b.appEditor(w.ID, ""); err == nil {
			t.Error("imported app opened for direct editing")
		}
	})
	action("copy-app")
	var as *assistWin
	h.on(func() { as = b.cur().ai })
	if as == nil || as.draft == nil || as.draft.id == w.ID || as.draft.html != first {
		t.Fatal("missing independent editor")
	}
	id := as.draft.id
	if _, ok := p.LocalStorage(id.Origin()).Get("private"); ok {
		t.Fatal("copied app data")
	}
	if err := p.LocalStorage(id.Origin()).Set("saved", "copy-only"); err != nil {
		t.Fatal(err)
	}
	h.on(func() { b.assistSend(assistReq{kind: reqPlain, q: "Change the title", shown: "Change the title"}) })
	h.waitFor("approval", func() bool { return as.confirm != nil })
	h.on(func() { b.answerConfirmNow(true) })
	h.waitFor("preview", func() bool { as.mu.Lock(); defer as.mu.Unlock(); return !as.running && b.cur().htmlPreview })
	action("save-app")
	h.waitFor("updated copy", func() bool { return pageWidget(b.cur().url) == id && b.cur().title == "Revised" })
	if _, err := s.Restore(id, 2, 1); err != nil {
		t.Fatal(err)
	}
	h.waitFor("restored copy", func() bool { return pageWidget(b.cur().url) == id && b.cur().title == "Original" })
	if v, _ := p.LocalStorage(id.Origin()).Get("saved"); v != "copy-only" {
		t.Fatal("restore lost copy data")
	}
	if src, err := s.ReadFile(w.ID, "index.html"); err != nil || string(src) != first || len(s.List()) != 2 {
		t.Fatal("changed original or added extra apps")
	}
}
