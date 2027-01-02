package ui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"maps"
	"slices"

	"golang.org/x/image/draw"

	"browser/assistant"
	"browser/internal/i18n"
	"browser/internal/widgetid"
	"browser/profile/widgets"
)

// A draft belongs to one preview. Only browser chrome can choose an
// existing installation or save a revision. The model supplies project files only.
type appDraft struct {
	files                 map[string]string
	original              []string
	tests                 []widgets.PreviewTest
	checked               bool
	html, name, container string
	chatID                string
	sourceAt              int // transcript length before first edit request
	id                    widgetid.ID
	base                  <-chan struct{}
	saved                 bool
}

func (b *Browser) appDraftMenu(act func(func()) func()) []popItem {
	t := b.cur()
	if t == nil || b.prof == nil {
		return nil
	}
	var items []popItem
	add := func(id, label string, f func()) {
		items = append(items, popItem{kind: itemAction, id: id, label: label, act: act(func() {
			if b.cur() == t {
				f()
			}
		})})
	}
	if t.htmlPreview && t.draft != nil {
		d := t.draft
		if !b.curPrivate() && !d.saved {
			label := i18n.T("assistant_preview.save", "Save as new app")
			if d.id != "" {
				label = i18n.T("assistant_preview.update", "Update app")
			}
			if d.id != "" && len(d.tests) > 0 && !d.checked {
				label = i18n.T("assistant_preview.unverified", "Update without passing saved tests")
			}
			add("save-app", label, func() { b.saveAppDraft(t, d) })
			if d.id != "" && len(d.tests) > 0 && !d.checked {
				add("reset-app-tests", i18n.T("assistant_preview.reset_tests", "Update and reset saved tests"), func() {
					old := d.tests
					d.tests = []widgets.PreviewTest{}
					b.saveAppDraft(t, d)
					if !d.saved {
						d.tests = old
					}
				})
			}
		}
		for _, other := range b.tabs {
			if other.ai != nil && other.ai.draft == d && b.isTabPrivate(other) == b.curPrivate() {
				add("back-ai", i18n.T("assistant_preview.back", "Back to AI chat"), func() {
					if i := b.tabIndex(other); i >= 0 {
						b.switchTab(i)
						b.focusAssistPane()
					}
				})
				break
			}
		}
	}
	if b.curPrivate() {
		return items
	}
	if id := pageWidget(t.url); id != "" {
		if s, err := b.prof.Widgets(); err == nil {
			if w, ok := s.Get(id); ok && w.Kind == widgets.Offline {
				switch w.Source {
				case widgets.Made:
					add("edit-app", i18n.T("assistant_preview.edit", "Edit app with AI"), func() { b.editAppDraft(t, id) })
				case widgets.Imported:
					add("copy-app", i18n.T("assistant_preview.copy_edit", "Make a copy to edit with AI"), func() {
						b.copyAppForEditing(t, s, id)
					})
				}
			}
		}
	}
	if b.phoneLayout() {
		add("apps", i18n.T("internalpages_widgets.title", "App Library"), func() { b.openInternal("about:apps") })
	}
	return items
}

func (b *Browser) copyAppForEditing(t *tab, s *widgets.Store, id widgetid.ID) {
	if pageWidget(t.url) != id {
		return
	}
	d, err := b.readAppDraft(id, t.ctr.id, widgets.Imported)
	if err != nil {
		b.showToast(err.Error())
		return
	}
	copyApp, err := s.CopyImported(id, d.base, i18n.T("assistant_preview.copy_name", "Copy of {name}", "name", d.name))
	if err != nil {
		b.showToast(err.Error())
		return
	}
	b.editAppDraft(t, copyApp.ID)
}

// appEditor reads a fresh copy, never the source of a historical preview.
func (b *Browser) appEditor(id widgetid.ID, container string) (*appDraft, error) {
	return b.readAppDraft(id, container, widgets.Made)
}

func (b *Browser) readAppDraft(id widgetid.ID, container string, expected widgets.Source) (*appDraft, error) {
	if b.curPrivate() || b.prof == nil || b.prof.Private() {
		return nil, widgets.ErrNotFound
	}
	s, err := b.prof.Widgets()
	if err != nil {
		return nil, err
	}
	w, ok := s.Get(id)
	files, err := s.Files(id)
	if !ok || w.Kind != widgets.Offline || w.Source != expected || err != nil || len(files) > 17 {
		return nil, errors.New(i18n.T("assistant_preview.unsupported", "Choose a supported offline app made here."))
	}
	project := appProject{files: make(map[string]string)}
	var total int64
	for _, file := range files {
		total += file.Size
		if total > previewLimit {
			return nil, errors.New(i18n.T("assistant_preview.unsupported", "Choose a supported offline app made here."))
		}
		data, err := s.ReadFile(id, file.Path)
		if err != nil {
			return nil, err
		}
		switch {
		case file.Path == "index.html":
			project.entry = string(data)
		case projectBinary(file.Path):
			project.files[file.Path] = base64.StdEncoding.EncodeToString(data)
		default:
			project.files[file.Path] = string(data)
		}
	}
	if _, err := project.patch("", nil); err != nil {
		return nil, errors.New(i18n.T("assistant_preview.unreadable", "Could not read the app source."))
	}
	tests, err := s.PreviewTests(id)
	if err != nil {
		return nil, err
	}
	return &appDraft{tests: tests, html: project.entry, files: project.files, original: slices.Collect(maps.Keys(project.files)), name: w.Name, id: id, base: w.Invalidated(), container: container}, nil
}

func (as *assistWin) attachEditor(d *appDraft) bool {
	as.mu.Lock()
	defer as.mu.Unlock()
	if as.running {
		return false
	}
	if as.conv != nil {
		d.sourceAt = len(as.conv.Messages)
	}
	as.draft = d
	as.addLocked(&chatItem{kind: chatNotice, historyHint: true, text: i18n.T("assistant_preview.edit_notice", "Describe a change to {name}. Sending your message shares the app source with your model provider. Saved app data stays on this device.", "name", d.name)})
	return true
}

func (b *Browser) editAppDraft(t *tab, id widgetid.ID) {
	if b.curPrivate() || b.prof == nil || b.prof.Private() {
		return
	}
	draft, err := b.appEditor(id, t.ctr.id)
	if err != nil {
		b.showToast(err.Error())
		return
	}
	var saved *assistant.SavedChat
	if x := b.assistApp(); x != nil && x.settings().SaveChats {
		if c, ok := x.chatStore().AppChat(id, t.ctr.id); ok {
			saved = &c
		}
	}
	chat := b.openAITab(saved)
	if chat == nil {
		return
	}
	// Reusing a tab must not discard an unsaved preview.
	if old := chat.ai.draft; old != nil {
		if old.id == id && old.base == draft.base && old.container == draft.container {
			return
		}
		for _, tab := range b.tabs {
			if tab.htmlPreview && tab.draft == old && !old.saved {
				chat = b.openAITab(nil)
				if chat == nil {
					return
				}
				break
			}
		}
	}
	if !chat.ai.attachEditor(draft) {
		b.showToast(i18n.T("assistant_preview.busy", "Wait for the current reply to finish, then reopen the app editor."))
	}
}

func (d *appDraft) save(s *widgets.Store) error { return d.saveWithThumbnail(s, nil) }

func (d *appDraft) saveWithThumbnail(s *widgets.Store, thumbnail []byte) error {
	if d.saved || !validPreviewHTML(d.html) {
		return errors.New("invalid or already saved app preview")
	}
	write, err := d.project().contents()
	if err != nil {
		return err
	}
	var remove []string
	for _, file := range d.original {
		if _, ok := write[file]; !ok {
			remove = append(remove, file)
		}
	}
	id := d.id
	if id == "" {
		w, err := s.Create(d.name, widgets.Offline, nil, widgets.Made)
		if err != nil {
			return err
		}
		id = w.ID
	} else if w, ok := s.Get(id); !ok || d.base == nil || w.Source != widgets.Made || w.Kind != widgets.Offline || w.Invalidated() != d.base {
		return errors.New("app changed or was removed; reopen it to edit the latest version")
	}
	_, err = s.Apply(id, widgets.Change{Thumbnail: thumbnail, PreviewTests: d.tests, IfCurrent: d.base, Write: write, Delete: remove, Author: "assistant"})
	if err != nil {
		if d.id == "" {
			_ = s.Delete(id)
		}
		return err
	}
	d.id, d.saved = id, true
	d.original = slices.Collect(maps.Keys(d.files))
	if w, ok := s.Get(id); ok {
		d.base = w.Invalidated()
	}
	return nil
}

func (b *Browser) saveAppDraft(t *tab, d *appDraft) {
	if t != b.cur() || !t.htmlPreview || t.draft != d || b.curPrivate() || b.prof == nil || b.prof.Private() {
		return
	}
	if widgets.CleanName(d.name) == "" {
		d.name = i18n.T("assistant_preview.untitled", "Untitled app")
	}
	s, err := b.prof.Widgets()
	if err == nil {
		err = d.saveWithThumbnail(s, previewThumbnail(t))
	}
	if err != nil {
		b.showToast(err.Error())
		return
	}
	if x := b.assistApp(); d.chatID != "" && x != nil && x.settings().SaveChats {
		if err := x.chatStore().LinkApp(d.chatID, d.id, d.container); err != nil {
			b.showToast(i18n.T("assistant_preview.link_failed", "App saved. Could not link the conversation."))
		}
	}
	for i, existing := range b.tabs {
		if !b.isTabPrivate(existing) && existing.ctr.id == d.container && pageWidget(existing.url) == d.id {
			b.switchTab(i)
			b.closeTab(b.tabIndex(t))
			return
		}
	}
	if b.newTabIn(d.id.Origin()+"/", d.container) != nil {
		b.closeTab(b.tabIndex(t))
	} else {
		b.showToast(i18n.T("assistant_preview.saved", "Saved in the App Library."))
	}
}

// Only sample the isolated preview while the user is saving it. Never
// open an installed app to generate an image or read a browser window.
func previewThumbnail(t *tab) []byte {
	if t == nil || !t.htmlPreview || t.page == nil {
		return nil
	}
	var thumb *image.RGBA
	t.page.ReadFrame(func(src *image.RGBA, _ image.Rectangle) {
		if src == nil || src.Bounds().Empty() {
			return
		}
		thumb = image.NewRGBA(image.Rect(0, 0, 320, 180))
		r := src.Bounds()
		if r.Dx()*9 > r.Dy()*16 {
			x := (r.Dx() - r.Dy()*16/9) / 2
			r.Min.X += x
			r.Max.X -= x
		} else {
			r.Max.Y = r.Min.Y + max(1, r.Dx()*9/16)
		}
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), src, r, draw.Src, nil)
	})
	if thumb == nil {
		return nil
	}
	var buf bytes.Buffer
	for _, quality := range []int{82, 52, 30} {
		buf.Reset()
		if jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: quality}) == nil && buf.Len() <= widgets.MaxThumbnail {
			return buf.Bytes()
		}
	}
	return nil
}
