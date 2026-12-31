package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"browser/assistant"
	"browser/internal/widgetid"
	"browser/profile"
)

func TestAppProject(t *testing.T) {
	p := profile.OpenInMemory()
	defer p.Close()
	h := startTabs(t, Config{Profile: p}, false)
	defer h.stop()
	b := h.b
	s, err := p.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	var chat *tab
	h.on(func() { chat = b.openAITab(nil) })
	ts := assistant.NewToolSet()
	b.addHTMLPreviewTool(ts, runParams{as: chat.ai})
	ctx := context.Background()
	check := ts.Get("test_html_preview")
	open := ts.Get("open_html_preview")
	if !json.Valid(check.Spec.Schema) || !json.Valid(open.Spec.Schema) {
		t.Fatal("invalid schema")
	}
	const entry = `<html><head><title>Start</title><link rel="stylesheet" href="app.css"></head><body><button id="go">Go</button><script src="./logic/main.js"></script></body></html>`
	const script = `document.querySelector("#go").onclick=function(){document.title="Clicked"}`
	files := map[string]string{"app.css": "button{color:red}", "logic/main.js": script, "pic.png": "AQID"}
	test := func(in previewCheck) bool {
		t.Helper()
		out, err := check.Run(ctx, mustPreviewJSON(t, in))
		if err != nil {
			t.Fatal(err)
		}

		return !out.IsError
	}
	if !test(previewCheck{HTML: entry, Files: files, Steps: []previewStep{{Click: "#go"}}, Expect: "Clicked"}) {
		t.Fatal("script did not run")
	}
	if test(previewCheck{Files: map[string]string{"logic/main.js": "void 0"}, Expect: "Start"}) {
		t.Fatal("regression missed")
	}
	if _, err := open.Run(ctx, []byte(`{"name":"Sample"}`)); err != nil {
		t.Fatal(err)
	}
	var d *appDraft
	h.on(func() { d = b.cur().draft })
	if !maps.Equal(d.files, files) || !d.checked || d.html != entry {
		t.Fatal("lost passing snapshot")
	}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	h.on(func() {
		b.switchTab(b.tabIndex(chat))
		editor, e := b.appEditor(d.id, "")
		if e != nil {
			t.Error(e)
			return
		}
		if strings.Contains(editor.project().source(), "AQID") || !strings.Contains(editor.project().source(), "logic/main.js") {
			t.Error("wrong source context")
		}
		chat.ai.attachEditor(editor)
	})
	ts = assistant.NewToolSet()
	b.addHTMLPreviewTool(ts, runParams{as: chat.ai})
	open = ts.Get("open_html_preview")
	if _, err := open.Run(ctx, []byte(`{"files":{"app.css":"button{color:blue}","pic.png":""}}`)); err != nil {
		t.Fatal(err)
	}
	h.on(func() { d = b.cur().draft })
	if d.checked || d.files["logic/main.js"] != script {
		t.Fatal("partial update")
	}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadFile(d.id, "pic.png"); err == nil {
		t.Fatal("asset not removed")
	}
	if _, err := s.Undo(d.id); err != nil {
		t.Fatal(err)
	}
	if data, err := s.ReadFile(d.id, "pic.png"); err != nil || string(data) != "\x01\x02\x03" {
		t.Fatal("asset not restored", err)
	}
}

func TestAppProjectLimits(t *testing.T) {
	p := appProject{entry: "<html></html>"}
	for _, patch := range []map[string]string{{"../a.js": "a"}, {"x.png": "?"}, {"x.js": strings.Repeat("x", previewLimit)}, {"widget.json": "{}"}} {
		if _, err := p.patch("", patch); err == nil {
			t.Fatal("expected invalid project")
		}
	}
}

func TestAppProjectResources(t *testing.T) {
	p, err := (appProject{}).patch(`<html><img src="pic.png"><link rel="stylesheet" href="./a.css"></html>`, map[string]string{"pic.png": base64.StdEncoding.EncodeToString(make([]byte, 100<<10)), "a.css": "body{color:red}"})
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := p.preview()
	if err != nil || !strings.Contains(rendered, "data:image/png;base64,") || !strings.Contains(rendered, "data:text/css;base64,") {
		t.Fatal("missing embedded resources", err)
	}
	q, err := p.patch("", map[string]string{"pic.png": ""})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.preview(); err == nil {
		t.Fatal("missing image accepted")
	}
	if _, err = p.preview(); err != nil {
		t.Fatal("previous snapshot changed", err)
	}
}

func TestAppProjectRestore(t *testing.T) {
	dir := t.TempDir()
	const entry = `<html><title>Project</title><script src="logic.js"></script></html>`
	var id widgetid.ID
	for phase := 0; phase < 2; phase++ {
		func() {
			p, err := profile.Open(profile.Options{Dir: dir, CacheBytes: -1})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			s, err := p.Widgets()
			if err != nil {
				t.Fatal(err)
			}
			if phase == 0 {
				d := appDraft{html: entry, name: "Test", files: map[string]string{"logic.js": `document.title="First"`, "badge.svg": "<svg/>"}}
				if err = d.save(s); err != nil {
					t.Fatal(err)
				}
				id = d.id
				return
			}
			h := startTabs(t, Config{Profile: p, Home: id.Origin() + "/"}, false)
			defer h.stop()
			b := h.b
			title := func(want string) { h.waitFor(want, func() bool { return b.cur().title == want }) }
			title("First")
			var draft *appDraft
			h.on(func() { draft, err = b.appEditor(id, "") })
			if err != nil {
				t.Fatal(err)
			}
			if draft.files["badge.svg"] != "<svg/>" {
				t.Fatal("missing asset")
			}
			draft.files["logic.js"] = `document.title="Second"`
			delete(draft.files, "badge.svg")
			if err := draft.save(s); err != nil {
				t.Fatal(err)
			}
			title("Second")
			if _, err := s.Restore(id, 2, 1); err != nil {
				t.Fatal(err)
			}
			title("First")
			if asset, err := s.ReadFile(id, "badge.svg"); err != nil || string(asset) != "<svg/>" {
				t.Fatal("incomplete restore", err)
			}
		}()
	}
}
