package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"browser/assistant"
	"browser/engine"
	"browser/internal/widgetid"
	"browser/profile"
)

func TestPreviewCheckAndRepair(t *testing.T) {
	h := startTabs(t, Config{}, false)
	b := h.b
	ts := assistant.NewToolSet()
	b.addHTMLPreviewTool(ts, runParams{as: &b.asReg})
	if ts.Get("test_html_preview") != nil {
		t.Fatal("web panel got preview tests")
	}
	var chat *tab
	h.on(func() { chat = b.openAITab(nil) })
	b.addHTMLPreviewTool(ts, runParams{as: chat.ai})
	check := ts.Get("test_html_preview")
	open := ts.Get("open_html_preview")
	ctx := context.Background()
	if check.Describe(ctx, nil).Risk != assistant.RiskAct {
		t.Fatal("missing confirmation")
	}
	if _, err := open.Run(ctx, []byte("{}")); err == nil {
		t.Fatal("opened missing candidate")
	}
	const broken = `<html><title>Start</title><button id="inc" onclick="throw new Error('broken handler')">Add</button></html>`
	const fixed = `<html><title>Start</title><button id="inc" onclick="document.title='Count 1';this.textContent='Done'">Add</button></html>`
	test := func(src string, pic bool) assistant.ToolOutput {
		t.Helper()
		args, _ := json.Marshal(previewCheck{HTML: src, Steps: []previewStep{{Click: "#inc"}}, Expect: "Count 1", Screenshot: pic})
		out, err := check.Run(ctx, args)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	bad := test(broken, false)
	if !bad.IsError || !strings.Contains(bad.Parts[0].Text, "broken handler") || !strings.Contains(bad.Parts[0].Text, "Expected text absent") {
		t.Fatalf("missing diagnostics: %+v", bad.Parts)
	}
	if _, err := open.Run(ctx, []byte("{}")); err == nil {
		t.Fatal("failed candidate opened by name")
	}
	good := test(fixed, true)
	text := good.Parts[0].Text
	if good.IsError || !strings.Contains(text, "Start") || !strings.Contains(text, "Done") || !strings.Contains(text, "Expected text found") || !strings.Contains(text, "<untrusted-page-content") {
		t.Fatal(text)
	}
	if len(good.Parts) != 2 || good.Parts[1].Image == nil || len(good.Parts[1].Image.Data) == 0 {
		t.Fatal("missing screenshot")
	}
	if out := test(broken, false); !out.IsError {
		t.Fatal("broken revision passed")
	}
	if _, err := check.Run(ctx, []byte("{}")); err == nil {
		t.Fatal("test budget exceeded")
	}
	h.on(func() {
		if b.cur() != chat || chat.ai.draft != nil {
			t.Error("test modified the chat or opened a tab")
		}
	})
	if _, err := open.Run(ctx, []byte(`{"name":"Counter"}`)); err != nil {
		t.Fatal(err)
	}
	var visible *engine.Page
	h.on(func() {
		if !b.cur().htmlPreview || b.cur().draft.html != fixed {
			t.Error("wrong candidate")
		}
		visible, _ = b.cur().page.(*engine.Page)
	})
	load, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if visible == nil || visible.WaitIdle(load) != nil {
		t.Fatal("visible preview did not load")
	}
	if !visible.Do(load, func(d *engine.Doc) {
		if d.AgentInfo().Title != "Start" {
			t.Error("test state reached visible preview")
		}
	}) {
		t.Fatal("could not inspect preview")
	}
	if _, err := check.Run(ctx, []byte("{}")); err == nil {
		t.Fatal("tested after opening")
	}
}

func TestPreviewCheckScope(t *testing.T) {
	h := startTabs(t, Config{}, false)
	b := h.b
	ts := assistant.NewToolSet()
	var chat *tab
	h.on(func() { chat = b.openAITab(nil) })
	b.addHTMLPreviewTool(ts, runParams{as: chat.ai, pc: assistant.ProviderConfig{NoVision: true}})
	check := ts.Get("test_html_preview")
	const src = `<html><title>Start</title><body style="margin:0"><button style="width:100px;height:80px" onclick="document.title='Clicked'">Add</button><script>window.onkeydown=e=>{if(document.title==='Clicked')document.title=e.key}</script></body></html>`
	x, y := 30, 30
	args := mustPreviewJSON(t, previewCheck{HTML: src, Steps: []previewStep{{X: &x, Y: &y}, {Key: "ArrowRight"}}, Expect: "ArrowRight", Screenshot: true})
	h.on(func() { b.openAITab(nil) })
	if _, err := check.Run(context.Background(), args); err == nil {
		t.Fatal("tested from another chat")
	}
	h.on(func() { b.switchTab(b.tabIndex(chat)) })
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	slow := mustPreviewJSON(t, previewCheck{HTML: src, Steps: []previewStep{{Wait: 1000}}})
	if _, err := check.Run(ctx, slow); err == nil {
		t.Fatal("cancelled test completed")
	}
	out, err := check.Run(context.Background(), args)
	if err != nil || out.IsError || len(out.Parts) != 1 {
		t.Fatalf("input or text-only check: %v %+v", err, out.Parts)
	}
	other := assistant.NewToolSet()
	b.addHTMLPreviewTool(other, runParams{as: chat.ai})
	if _, err := other.Get("open_html_preview").Run(context.Background(), []byte("{}")); err == nil {
		t.Fatal("candidate leaked across turns")
	}
	if _, err := check.Run(context.Background(), []byte(`{"steps":[{},{},{},{},{},{},{}]}`)); err == nil {
		t.Fatal("accepted excessive steps")
	}
	out, err = check.Run(context.Background(), []byte(`{"steps":[{"click":"#absent"}]}`))
	if err != nil || !out.IsError || !strings.Contains(out.Parts[0].Text, "Step 1 failed") {
		t.Fatalf("missing control: %v %+v", err, out.Parts)
	}
}

func mustPreviewJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Exercise the actual assistant loop, including the two separate approvals
// to run a check and show an interactive preview.
func TestPreviewCheckApproval(t *testing.T) {
	t.Run("vision", func(t *testing.T) { checkPreviewApproval(t, false) })
	t.Run("text-only", func(t *testing.T) { checkPreviewApproval(t, true) })
}

func checkPreviewApproval(t *testing.T, rejectImages bool) {
	const src = `<html><title>Before</title><button onclick="document.title='After'">Go</button></html>`
	args := string(mustPreviewJSON(t, previewCheck{HTML: src, Steps: []previewStep{{Click: "button"}}, Expect: "After", Screenshot: true}))
	fm := &fakeModel{steps: []func(string) string{
		func(string) string { return fakeToolCall("a", "test_html_preview", args) },
		func(body string) string {
			if strings.Contains(body, "Expected text found") {
				t.Error("declined check ran")
			}
			return fakeText("Stopped")
		},
		func(string) string { return fakeToolCall("b", "test_html_preview", args) },
		func(body string) string {
			if !strings.Contains(body, "Expected text found") {
				t.Error("test report missing")
			}
			return fakeToolCall("c", "open_html_preview", `{"name":"Example"}`)
		},
		func(string) string { return fakeText("Opened") },
	}}
	var images atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if bytes.Contains(body, []byte("data:image/jpeg;base64,")) {
			images.Add(1)
			if rejectImages {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"this server was started without image input (--vision), so it cannot read images"}}`)
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		fm.ServeHTTP(w, r)
	}))
	defer server.Close()
	h := startTabs(t, Config{}, false)
	assistSetup(t, h, server.URL)
	b := h.b
	var as *assistWin
	h.on(func() { as = b.openAITab(nil).ai })
	send := func() {
		h.on(func() { b.assistSend(assistReq{kind: reqPlain, q: "Test the button", shown: "Test the button"}) })
	}
	approve := func(tool string, allow bool) {
		t.Helper()
		h.waitFor(tool, func() bool { return as.confirm != nil })
		h.on(func() {
			if as.confirm.act.Tool != tool || b.cur().ai != as || as.draft != nil {
				t.Error("unexpected action or premature preview")
			}
			b.answerConfirmNow(allow)
		})
	}
	idle := func() bool { as.mu.Lock(); defer as.mu.Unlock(); return !as.running }
	send()
	approve("test_html_preview", false)
	h.waitFor("decline", idle)
	send()
	approve("test_html_preview", true)
	approve("open_html_preview", true)
	h.waitFor("fresh preview", func() bool { return idle() && b.cur().htmlPreview && b.cur().draft.html == src })
	if rejectImages && images.Load() != 1 || !rejectImages && images.Load() < 1 {
		t.Fatalf("requests with screenshots: %d", images.Load())
	}
	h.on(func() {
		if as.draft.saved {
			t.Error("preview was saved automatically")
		}
	})
}

// A new browser process can replay an assertion even without chat history.
func TestPreviewCheckPersistent(t *testing.T) {
	dir := t.TempDir()
	const first = `<html><title>Start</title><button id="inc" onclick="document.title='Count 1'">Add</button></html>`
	var id widgetid.ID
	for phase := 0; phase < 2; phase++ {
		func() {
			p, err := profile.Open(profile.Options{Dir: dir, CacheBytes: -1})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			h := startTabs(t, Config{Profile: p}, false)
			defer h.stop()
			b := h.b
			s, err := p.Widgets()
			if err != nil {
				t.Fatal(err)
			}
			var chat *tab
			h.on(func() {
				chat = b.openAITab(nil)
				if phase == 1 {
					d, err := b.appEditor(id, "")
					if err != nil {
						t.Error(err)
						return
					}
					chat.ai.attachEditor(d)
				}
			})
			ts := assistant.NewToolSet()
			b.addHTMLPreviewTool(ts, runParams{as: chat.ai})
			ctx := context.Background()
			run := func(in previewCheck) assistant.ToolOutput {
				t.Helper()
				args, _ := json.Marshal(in)
				out, err := ts.Get("test_html_preview").Run(ctx, args)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			open := func() error { _, err := ts.Get("open_html_preview").Run(ctx, []byte(`{"name":"Sample"}`)); return err }
			if phase == 0 {
				if out := run(previewCheck{HTML: first, Steps: []previewStep{{Click: "#inc"}}, Expect: "Count 1"}); out.IsError {
					t.Fatal(out)
				}
			} else {
				broken := strings.Replace(first, "Count 1", "Count 0", 1)
				bad := run(previewCheck{HTML: broken, Expect: "Start"})
				if !bad.IsError || len(bad.Parts) < 3 || !strings.Contains(bad.Parts[1].Text, "Saved test 1 failed") || !strings.Contains(bad.Parts[1].Text, "Count 1") {
					t.Fatal(bad)
				}
				if open() == nil {
					t.Fatal("opened failed revision by name")
				}
				fixed := strings.Replace(first, ">Add<", ">Increment<", 1)
				good := run(previewCheck{HTML: fixed, Expect: "Start"})
				if good.IsError || len(good.Parts) < 2 || !strings.Contains(good.Parts[1].Text, "Saved test 1 passed") {
					t.Fatal(good)
				}
			}
			if err := open(); err != nil {
				t.Fatal(err)
			}
			h.on(func() {
				d := b.cur().draft
				if !d.checked || len(d.tests) != phase+1 {
					t.Error("wrong tests on preview")
				}
				if err := d.save(s); err != nil {
					t.Error(err)
				}
				id = d.id
			})
			if phase == 1 {
				if _, err := s.Restore(id, 2, 1); err != nil {
					t.Fatal(err)
				}
				if tests, err := s.PreviewTests(id); err != nil || len(tests) != 1 || tests[0].Expect != "Count 1" {
					t.Fatal(tests, err)
				}
				if _, err := s.Undo(id); err != nil {
					t.Fatal(err)
				}
				if tests, err := s.PreviewTests(id); err != nil || len(tests) != 2 {
					t.Fatal(tests, err)
				}
			}
		}()
	}
}

func TestPreviewCheckRetention(t *testing.T) {
	tests := rememberPreviewTest(nil, previewCheck{Expect: "A", HTML: "source", Screenshot: true})
	for _, want := range []string{"B", "B", "C", "D"} {
		tests = rememberPreviewTest(tests, previewCheck{Expect: want})
	}
	x := 1
	tests = rememberPreviewTest(tests, previewCheck{Steps: []previewStep{{X: &x, Y: &x}}, Expect: "E"})
	tests = rememberPreviewTest(tests, previewCheck{Expect: " "})
	if len(tests) != 3 || tests[0].Expect != "D" || tests[1].Expect != "C" || tests[2].Expect != "B" {
		t.Fatal(tests)
	}
}
