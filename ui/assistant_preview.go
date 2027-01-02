package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"browser/assistant"
	"browser/engine"
	"browser/internal/i18n"
	"browser/netload"
)

const previewLimit = 128 << 10

func (b *Browser) addHTMLPreviewTool(ts *assistant.ToolSet, rp runParams) {
	// Only dedicated chats get this tool. Their transcript is not sourced
	// from a webpage and the resulting tab has no access to the profile.
	if !rp.as.dedicated {
		return
	}
	// The assistant loop invokes tools serially. Keep candidates local to
	// this turn so a later chat cannot publish an earlier test.
	turn := rp.preview
	if turn == nil {
		turn = &previewTurn{}
	}
	addStageTool(ts, turn)
	b.addPreviewTestTool(ts, rp, turn)
	ts.Add(&assistant.Tool{
		Spec: assistant.ToolSpec{Name: "open_html_preview", Description: "Open a complete self-contained HTML/CSS/JavaScript demo or game in an isolated offline tab. Use this when the user asks to build and run a preview, instead of asking them to copy code. No network or local files.", Schema: json.RawMessage(`{"type":"object","properties":{` + projectFilesSchema + `,"name":{"type":"string","description":"Short app name"},"html":{"type":"string","description":"Complete HTML source, without Markdown fences, at most 128 KiB. Omit to open the last successful test_html_preview candidate from this turn unchanged."}},"additionalProperties":false}`)},
		Describe: func(context.Context, json.RawMessage) assistant.Action {
			return assistant.Action{Title: i18n.T("assistant_preview.open", "Open isolated HTML preview"), Risk: assistant.RiskAct}
		},
		Run: func(ctx context.Context, args json.RawMessage) (assistant.ToolOutput, error) {
			var in struct {
				HTML, Name string
				Files      map[string]string
			}
			if len(args) > previewArgLimit() || json.Unmarshal(args, &in) != nil {
				return assistant.ToolOutput{}, errors.New("invalid preview arguments")
			}
			if turn.opened {
				return assistant.ToolOutput{}, errors.New("only one HTML preview can be opened per message")
			}
			result := make(chan error, 1)
			b.postUser(func() {
				if ctx.Err() != nil {
					result <- ctx.Err()
					return
				}
				t := b.cur()
				if t == nil || t.ai != rp.as || b.as != rp.as {
					result <- errors.New("switch back to the AI tab before opening a preview")
					return
				}
				prev := t.ai.draft
				if turn.staged && in.HTML == "" && len(in.Files) == 0 {
					result <- errors.New("test the staged files before opening by name")
					return
				}
				candidate := turn.passed
				if in.HTML != "" || len(in.Files) > 0 {
					base := prev.project()
					if turn.last.entry != "" {
						base = turn.last
					}
					var err error
					candidate, err = base.patch(in.HTML, in.Files)
					if err != nil {
						result <- err
						return
					}
				}
				if candidate.entry == "" {
					result <- errors.New("provide HTML or a passing test from this turn")
					return
				}
				rendered, err := candidate.preview()
				if err != nil {
					result <- err
					return
				}
				draft := &appDraft{html: candidate.entry, files: candidate.files, name: in.Name, container: t.ctr.id, chatID: t.ai.savedID()}
				if prev != nil {
					draft.id, draft.base, draft.container = prev.id, prev.base, prev.container
					draft.tests = prev.tests
					draft.original = prev.original
				}
				if candidate.entry == turn.passed.entry && maps.Equal(candidate.files, turn.passed.files) {
					draft.tests = turn.tests
					draft.checked = true
				}
				err = b.openAssistantPreview(rendered)
				if err == nil {
					t.ai.draft = draft
					b.cur().draft = draft
					// Keep one runnable preview per chat. Replace the old
					// version only after the new page opened successfully.
					if prev != nil {
						for i, old := range b.tabs {
							if old.htmlPreview && old.draft == prev {
								b.closeTab(i)
								break
							}
						}
					}
					b.hideTextInput()
				}
				result <- err
			})
			select {
			case err := <-result:
				if err != nil {
					return assistant.ToolOutput{}, err
				}
				turn.opened = true
				return assistant.ToolOutput{Summary: "Opened isolated preview", Parts: []assistant.Part{{Kind: assistant.PartText, Text: "Opened the HTML in an isolated preview tab. The visible copy starts fresh. Report only observations from tests of this exact version."}}}, nil
			case <-ctx.Done():
				return assistant.ToolOutput{}, ctx.Err()
			}
		},
	})
}

func previewArgLimit() int { return previewLimit*6 + 1024 }

func validPreviewHTML(html string) bool {
	return len(html) <= previewLimit && validRenderedHTML(html)
}
func validRenderedHTML(html string) bool {
	if len(html) == 0 || len(html) > previewLimit*2 || !utf8.ValidString(html) || strings.ContainsRune(html, 0) {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(html))
	return (strings.HasPrefix(s, "<!doctype html") || strings.HasPrefix(s, "<html")) && strings.HasSuffix(s, "</html>")
}

func (b *Browser) openAssistantPreview(html string) error {
	if !validRenderedHTML(html) {
		return errors.New("invalid HTML preview")
	}
	if len(b.tabs) >= maxTabs {
		return errors.New("tab limit reached")
	}
	n := 0
	for _, t := range b.tabs {
		if t.htmlPreview && (b.as == nil || t.draft == nil || t.draft != b.as.draft) {
			n++
		}
	}
	if n >= 4 {
		return errors.New("close an existing HTML preview first (limit: four)")
	}
	t := &tab{zoom: b.defaultZoom(), title: i18n.T("assistant_preview.title", "Offline HTML preview"), url: "about:blank", htmlPreview: true}
	t.x.host.Store(b)
	if b.curPrivate() && b.canOpenPrivateTabs() {
		if !b.acquirePrivateTab() {
			return errors.New("could not create private preview tab")
		}
		t.priv = true
	}
	// Deliberately do not use tabPageConfig: it wires profile services,
	// permissions, clipboard, downloads and other browser privileges.
	w, h := b.pageSize()
	cfg := b.offlinePreviewConfig(html, w, h, t.zoom)
	cfg.OnFrame = func(_ *image.RGBA, dirty image.Rectangle) {
		t.post(func(b *Browser) {
			if b.cur() == t {
				b.pgRect = b.pgRect.Union(dirty)
			}
		})
	}
	t.page = engine.NewPage(cfg)
	b.tabs = append(b.tabs, t)
	b.switchTab(len(b.tabs) - 1)
	t.page.Navigate(cfg.InlinePreviewURL)
	return nil
}

// Both the visible preview and disposable test page run with the same isolation.
func (b *Browser) offlinePreviewConfig(html string, w, h int, zoom float64) engine.Config {
	src := "data:text/html;charset=utf-8;base64," + base64.StdEncoding.EncodeToString([]byte(html))
	return engine.Config{
		Width: w, Height: h, DPR: zoom, DisplayScale: b.cfg.DPR, Fonts: b.fonts,
		Loader:           &netload.Loader{InlineOnly: true, MaxBodySize: 2 << 20},
		ScriptingEnabled: true, ScriptTimeLimit: 2 * time.Second, InlinePreviewURL: src,
		Sandbox:        engine.Sandbox{On: true, Allow: "allow-scripts"},
		MobileViewport: b.mobileViewport(), MaxTouchPoints: b.touchPoints(), MediaPrefs: b.a11yp.media,
	}
}
