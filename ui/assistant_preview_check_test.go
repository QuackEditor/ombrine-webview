package ui

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"browser/assistant"
	"browser/engine"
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
	const src = `<html><title>Before</title><button onclick="document.title='After'">Go</button></html>`
	args := string(mustPreviewJSON(t, previewCheck{HTML: src, Steps: []previewStep{{Click: "button"}}, Expect: "After"}))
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
	server := httptest.NewServer(fm)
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
	h.on(func() {
		if as.draft.saved {
			t.Error("preview was saved automatically")
		}
	})
}
