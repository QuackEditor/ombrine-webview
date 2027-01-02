package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"browser/assistant"
)

func TestStagedBuildRetry(t *testing.T) {
	const entry = `<html><title>Start</title><button id="fire">Fire</button><script src="logic.js"></script></html>`
	stage := func(id, path, content string) string {
		args, _ := json.Marshal(map[string]string{"path": path, "content": content})
		return fakeToolCall(id, "stage_app_file", string(args))
	}
	fm := &fakeModel{steps: []func(string) string{
		func(body string) string {
			if !strings.Contains(body, "stage_app_file") {
				t.Error("missing tool")
			}
			return stage("entry", "index.html", entry)
		},
		func(body string) string {
			if !strings.Contains(body, "missing project file") {
				t.Error("no missing dependency hint")
			}
			return stage("script", "logic.js", `document.querySelector("#fire").onclick=()=>document.title="Hits 1"`)
		},
		func(string) string {
			return fakeToolCall("check", "test_html_preview", `{"steps":[{"click":"#fire"}],"expect":"Hits 1"}`)
		},
		func(body string) string {
			if !strings.Contains(body, "Expected text found") {
				t.Error("staged project did not run")
			}
			return fakeToolCall("open", "open_html_preview", `{"name":"Sample"}`)
		},
		func(string) string { return fakeText("Ready") },
	}}
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 2, 5:
			http.Error(w, "interrupted", 400)
			return
		}
		fm.ServeHTTP(w, r)
	}))
	defer server.Close()
	h := startTabs(t, Config{}, false)
	defer h.stop()
	assistSetup(t, h, server.URL)
	b := h.b
	var as *assistWin
	h.on(func() {
		as = b.openAITab(nil).ai
		b.assistSend(assistReq{kind: reqPlain, q: "Build a game", shown: "Build a game"})
	})
	idle := func() bool { as.mu.Lock(); defer as.mu.Unlock(); return !as.running }
	retry := func() {
		t.Helper()
		h.waitFor("interrupted generation", idle)
		h.on(func() {
			if as.draft != nil || b.cur().ai != as || as.retryPreview == nil {
				t.Error("missing recovery or published partial draft")
			}
			b.assistRetry()
		})
	}
	approve := func(tool string) {
		t.Helper()
		h.waitFor(tool, func() bool { return as.confirm != nil })
		h.on(func() {
			if as.confirm.act.Tool != tool {
				t.Errorf("unexpected confirmation %q", as.confirm.act.Tool)
			}
			b.answerConfirmNow(true)
		})
	}
	retry()
	approve("test_html_preview")
	retry()
	approve("open_html_preview")
	h.waitFor("finished", func() bool { return idle() && b.cur().htmlPreview })
	h.on(func() {
		if d := b.cur().draft; d == nil || !d.checked || d.saved || d.html != entry || len(d.files) != 1 || as.retryPreview != nil {
			t.Error("incorrect final draft")
		}
	})
	if n.Load() != 7 {
		t.Fatal("unexpected repeated model calls", n.Load())
	}
}

func TestStageScope(t *testing.T) {
	h := startTabs(t, Config{}, false)
	defer h.stop()
	b := h.b
	ctx := context.Background()
	tools := func(as *assistWin) *assistant.ToolSet {
		ts := assistant.NewToolSet()
		b.addHTMLPreviewTool(ts, runParams{as: as})
		return ts
	}
	if tools(&b.asReg).Get("stage_app_file") != nil {
		t.Fatal("stage available in web panel")
	}
	var as *assistWin
	h.on(func() { as = b.openAITab(nil).ai })
	ts := tools(as)
	stage := ts.Get("stage_app_file")
	if !json.Valid(stage.Spec.Schema) {
		t.Fatal("invalid schema")
	}
	run := func(tool *assistant.Tool, args string) error {
		out, err := tool.Run(ctx, []byte(args))
		if out.IsError {
			return errors.New(out.Summary)
		}
		return err
	}
	const entry = `{"path":"index.html","content":"<html><title>OK</title></html>"}`
	if err := run(stage, entry); err != nil {
		t.Fatal(err)
	}
	if err := run(stage, `{"path":"../bad.js","content":"BAD"}`); err == nil {
		t.Fatal("invalid patch")
	}
	if err := run(ts.Get("test_html_preview"), `{"expect":"OK"}`); err != nil {
		t.Fatal(err)
	}
	if err := run(stage, `{"path":"game.js","content":"void 0"}`); err != nil {
		t.Fatal(err)
	}
	if run(ts.Get("open_html_preview"), "{}") == nil {
		t.Fatal("opened stale check")
	}
	if run(tools(as).Get("test_html_preview"), "{}") == nil {
		t.Fatal("staging leaked across messages")
	}
	h.on(func() { b.openAITab(nil) })
	if err := run(stage, entry); err != nil {
		t.Fatal("background staging", err)
	}
	if run(ts.Get("test_html_preview"), "{}") == nil {
		t.Fatal("inactive chat executed code")
	}
	h.on(func() {
		if b.cur().ai == as || b.cur().ai.draft != nil {
			t.Error("wrong tab affected")
		}
	})

}

func TestStageReplacement(t *testing.T) {
	turn := &previewTurn{}
	ts := assistant.NewToolSet()
	addStageTool(ts, turn)
	stage := func(path, content string, fresh bool) error {
		args, _ := json.Marshal(map[string]any{"path": path, "content": content, "fresh": fresh})
		_, err := ts.Get("stage_app_file").Run(context.Background(), args)
		return err
	}
	if err := stage("index.html", "<html></html>", false); err != nil {
		t.Fatal(err)
	}
	if err := stage("app.js", "let a=1", false); err != nil {
		t.Fatal(err)
	}
	if err := stage("app.js", "let a=", false); err == nil || turn.last.files["app.js"] != "let a=1" {
		t.Fatal("syntax error replaced good script")
	}
	if err := stage("index.html", "<html>new</html>", true); err != nil || len(turn.last.files) != 0 {
		t.Fatal("stale companion", err)
	}
}

func TestStagedScriptDiagnostic(t *testing.T) {
	h := startTabs(t, Config{}, false)
	defer h.stop()
	b := h.b
	var as *assistWin
	h.on(func() { as = b.openAITab(nil).ai })
	ts := assistant.NewToolSet()
	b.addHTMLPreviewTool(ts, runParams{as: as})
	ctx := context.Background()
	for _, file := range []struct{ Path, Content string }{
		{"index.html", `<html><script src="logic.js"></script></html>`},
		{"logic.js", strings.Repeat("//padding\n", 100) + `throw new Error("broken game")`},
	} {
		if _, err := ts.Get("stage_app_file").Run(ctx, mustPreviewJSON(t, file)); err != nil {
			t.Fatal(err)
		}
	}
	out, err := ts.Get("test_html_preview").Run(ctx, []byte("{}"))
	if err != nil || !out.IsError || len(out.Parts) == 0 {
		t.Fatal("missing error", err)
	}
	report := out.Parts[0].Text
	if !strings.Contains(report, "logic.js") || !strings.Contains(report, "broken game") || strings.Contains(report, "base64,") {
		t.Fatal(report)
	}
}

func TestStageAnimatedResult(t *testing.T) {
	h := startTabs(t, Config{}, false)
	defer h.stop()
	b := h.b
	var as *assistWin
	h.on(func() { as = b.openAITab(nil).ai })
	ts := assistant.NewToolSet()
	b.addHTMLPreviewTool(ts, runParams{as: as})
	ctx := context.Background()
	const src = `<html><title>Start</title><button onclick="let n=++window.shots;setTimeout(()=>document.title='Hits '+n,240)">Fire</button><script>window.shots=0</script></html>`
	out, err := ts.Get("test_html_preview").Run(ctx, mustPreviewJSON(t, previewCheck{HTML: src, Steps: []previewStep{{Click: "button"}}, Expect: "Hits 1"}))
	if err != nil || out.IsError || !strings.Contains(out.Parts[0].Text, "Expected text found") {
		t.Fatal(out, err)
	}
}

func TestStageDeclinedTest(t *testing.T) {
	fm := &fakeModel{steps: []func(string) string{
		func(string) string {
			return fakeToolCall("file", "stage_app_file", `{"path":"index.html","content":"<html><title>Hidden</title></html>"}`)
		},
		func(string) string { return fakeToolCall("test", "test_html_preview", `{"expect":"Hidden"}`) },
		func(body string) string {
			if strings.Contains(body, "Expected text found") {
				t.Error("declined check executed")
			}
			return fakeText("Stopped")
		},
		func(string) string {
			return fakeToolCall("other", "stage_app_file", `{"path":"new.js","content":"void 0"}`)
		},
		func(body string) string {
			if !strings.Contains(body, "stage index.html first") {
				t.Error("previous project carried into new request")
			}
			return fakeText("No project")
		},
	}}
	server := httptest.NewServer(fm)
	defer server.Close()
	h := startTabs(t, Config{}, false)
	defer h.stop()
	b := h.b
	assistSetup(t, h, server.URL)
	var as *assistWin
	send := func(q string) { b.assistSend(assistReq{kind: reqPlain, q: q, shown: q}) }
	h.on(func() { as = b.openAITab(nil).ai; send("Build a game") })
	h.waitFor("test confirmation", func() bool { return as.confirm != nil })
	h.on(func() {
		if as.confirm.act.Tool != "test_html_preview" {
			t.Error("unexpected action")
		}
		b.answerConfirmNow(false)
	})
	idle := func() bool { as.mu.Lock(); defer as.mu.Unlock(); return !as.running }
	h.waitFor("declined", idle)
	h.on(func() { send("Start a different app") })
	h.waitFor("next request", idle)
	h.on(func() {
		if as.draft != nil || as.retryPreview != nil || b.cur().ai != as {
			t.Error("declined draft persisted")
		}
	})
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if fm.n != 5 {
		t.Fatal("unexpected model calls", fm.n)
	}
}

func TestStageBudget(t *testing.T) {
	ts := assistant.NewToolSet()
	addStageTool(ts, &previewTurn{})
	const entry = "<html></html>"
	for _, tc := range []struct {
		path, content string
		assetBytes    int
	}{
		{"index.html", entry, 0},
		{"pic.png", "AQID", 3},
		{"pic.png", "AQ==", 1},
	} {
		args, _ := json.Marshal(map[string]string{"path": tc.path, "content": tc.content})
		out, err := ts.Get("stage_app_file").Run(context.Background(), args)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("%d of %d project bytes remaining", previewLimit-len(entry)-tc.assetBytes, previewLimit)
		if !strings.Contains(out.Parts[0].Text, want) {
			t.Fatalf("expected %q in %q", want, out.Parts[0].Text)
		}
	}
}

func TestStageContinueAtLimit(t *testing.T) {
	fm := &fakeModel{steps: []func(string) string{
		func(string) string {
			return fakeToolCall("file", "stage_app_file", `{"path":"index.html","content":"<html><title>Hi</title></html>"}`)
		},
		func(body string) string {
			if !strings.Contains(body, "Staged index.html") {
				t.Error("entry never staged")
			}
			return fakeToolCall("other", "stage_app_file", `{"path":"new.js","content":"void 0"}`)
		},
		func(body string) string {
			if !strings.Contains(body, "Staged new.js") {
				t.Error("Continue lost the staged entry")
			}
			return fakeText("Done")
		},
	}}
	server := httptest.NewServer(fm)
	defer server.Close()
	h := startTabs(t, Config{}, false)
	defer h.stop()
	b := h.b
	assistSetup(t, h, server.URL)
	var as *assistWin
	send := func(q string, n int) {
		s := readAssistSettings(b.prof.Prefs())
		s.MaxSteps = n
		if err := writeAssistSettings(b.prof.Prefs(), s); err != nil {
			t.Error(err)
		}
		b.assistSend(assistReq{kind: reqPlain, q: q, shown: q})
	}
	idle := func() bool { as.mu.Lock(); defer as.mu.Unlock(); return !as.running }
	h.on(func() { as = b.openAITab(nil).ai; send("Build game", 1) })
	h.waitFor("limit", idle)
	h.on(func() {
		as.mu.Lock()
		item := as.chat[len(as.chat)-1]
		if !item.continueBuild || !item.retry {
			t.Error("missing Continue button")
		}
		as.mu.Unlock()
		b.assistRetry()
	})
	h.waitFor("second limit", idle)
	h.on(func() { b.assistRetry() })
	h.waitFor("end", idle)
	fm.mu.Lock()
	defer fm.mu.Unlock()
	if fm.n != 3 {
		t.Fatalf("got %d model requests, want 3", fm.n)
	}
}

func TestStageScriptPrefix(t *testing.T) {
	files := map[string]string{"common.js": "//me\n ", "main.js": "//me\n throw Error('boom')"}
	for i := 0; i < 100; i++ {
		got := previewScriptLocations(projectDataURL("main.js", files["main.js"])+":2", files)
		if got != "main.js:2" {
			t.Fatalf("incorrect source %s", got)
		}
	}
}
