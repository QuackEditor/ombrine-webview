package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"slices"
	"strings"
	"sync"
	"time"

	"browser/assistant"
	"browser/engine"
	"browser/internal/i18n"
	"browser/platform"
	"browser/profile/widgets"
)

type previewTurn struct {
	staged   bool
	tests    []widgets.PreviewTest
	passed   appProject // only successful checks can be opened by name
	last     appProject
	attempts int
	opened   bool
}

type previewCheck struct {
	Files      map[string]string
	HTML       string
	Steps      []previewStep
	Expect     string
	Screenshot bool
}

type previewStep struct {
	Click string
	X, Y  *int
	Key   string
	Wait  int `json:"wait_ms"`
}

const previewCheckSchema = `{
 "type":"object","additionalProperties":false,
 "properties":{
  ` + projectFilesSchema + `,
  "html":{"type":"string","description":"Complete offline HTML up to 128 KiB. Omit to test staged files or retest this turn."},
  "steps":{"type":"array","maxItems":6,"items":{"type":"object","additionalProperties":false,"properties":{
    "click":{"type":"string","description":"Unique CSS selector of a visible control"},
    "x":{"type":"integer"},"y":{"type":"integer"},
    "key":{"type":"string","description":"ArrowLeft, ArrowRight, ArrowUp, ArrowDown, Enter or Space"},
    "wait_ms":{"type":"integer","minimum":0,"maximum":1000}
  }}},
  "expect":{"type":"string","description":"Literal text expected in the final title or accessible outline. After the last input allow up to one extra second for animation unless wait_ms was set."},
  "screenshot":{"type":"boolean","description":"Include a final viewport image if the model accepts images"}
 }
}`

func (b *Browser) addPreviewTestTool(ts *assistant.ToolSet, rp runParams, turn *previewTurn) {
	ts.Add(&assistant.Tool{
		Spec: assistant.ToolSpec{Name: "test_html_preview", Description: "Before opening an app, run a fresh isolated copy. Inspect title, accessible content and console errors. Each step clicks a CSS selector or viewport x,y, presses a key, or waits. Optional wait_ms after input. Up to three tests per turn. Saved tests run automatically on this candidate. Passing checks with expected text and no coordinates are retained when the user saves. Test state is discarded.", Schema: json.RawMessage(previewCheckSchema)},
		Describe: func(context.Context, json.RawMessage) assistant.Action {
			return assistant.Action{Risk: assistant.RiskAct, Title: i18n.T("assistant_preview.test", "Test an offline app preview"), Detail: i18n.T("assistant_preview.test_detail", "Run this check and saved tests on temporary copies. Share results with the model. Saving the app also saves passing checks. App data stays on this device.")}
		},
		Run: func(ctx context.Context, args json.RawMessage) (assistant.ToolOutput, error) {
			var in previewCheck
			if turn.opened || turn.attempts >= 3 {
				return assistant.ToolOutput{}, errors.New("test before opening a preview, at most three times per turn")
			}
			if len(args) > previewArgLimit() || json.Unmarshal(args, &in) != nil || len(in.Steps) > 6 || len(in.Expect) > 256 {
				return assistant.ToolOutput{}, errors.New("invalid preview test arguments")
			}
			ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
			defer cancel()
			var candidate appProject
			var buildErr error
			var saved []widgets.PreviewTest
			ready := make(chan engine.Config, 1)
			b.postUser(func() {
				if ctx.Err() != nil || b.cur() == nil || b.cur().ai != rp.as || b.as != rp.as {
					close(ready)
					return
				}
				w, h := 800, 530
				if b.mobileViewport() {
					w, h = 360, 640
				}
				base := turn.last
				if base.entry == "" {
					base = rp.as.draft.project()
				}
				candidate, buildErr = base.patch(in.HTML, in.Files)
				if buildErr != nil {
					close(ready)
					return
				}
				rendered, err := candidate.preview()
				if err != nil {
					buildErr = err
					close(ready)
					return
				}
				cfg := b.offlinePreviewConfig(rendered, w, h, 1)
				cfg.DisplayScale = 1
				if d := rp.as.draft; d != nil {
					saved = d.tests
				}
				ready <- cfg
			})
			select {
			case <-ctx.Done():
				return assistant.ToolOutput{}, ctx.Err()
			case cfg, ok := <-ready:
				if buildErr != nil {
					return assistant.ToolOutput{}, buildErr
				}
				if !ok {
					return assistant.ToolOutput{}, errors.New("return to the requesting AI tab before testing")
				}
				for _, step := range in.Steps {
					if err := step.validate(cfg); err != nil {
						return assistant.ToolOutput{}, err
					}
				}
				turn.attempts++
				in.Screenshot = in.Screenshot && !rp.pc.NoVision
				turn.last = candidate
				if turn.tests != nil {
					saved = turn.tests
				}
				in.Files = candidate.files
				out, err := runPreviewCheck(ctx, cfg, in)
				if err != nil {
					return out, err
				}
				if err = replayPreviewTests(ctx, cfg, saved, candidate.files, &out); err != nil {
					return assistant.ToolOutput{}, err
				}
				if !out.IsError {
					turn.staged = false
					turn.passed = candidate
					turn.tests = rememberPreviewTest(saved, in)
				}
				return out, nil
			}
		},
	})
}

// Keep only portable inputs and a concrete expectation, never source,
// screenshots or page observations. Prefer the three latest distinct checks.
func rememberPreviewTest(saved []widgets.PreviewTest, in previewCheck) []widgets.PreviewTest {
	if strings.TrimSpace(in.Expect) == "" {
		return saved
	}
	test := widgets.PreviewTest{Expect: in.Expect}
	for _, step := range in.Steps {
		if step.X != nil || step.Y != nil {
			return saved
		}
		test.Steps = append(test.Steps, widgets.PreviewInput{Click: step.Click, Key: step.Key, Wait: step.Wait})
	}
	out := []widgets.PreviewTest{test}
	for _, old := range saved {
		if old.Expect == test.Expect && slices.Equal(old.Steps, test.Steps) {
			continue
		}
		out = append(out, old)
		if len(out) == widgets.MaxPreviewTests {
			break
		}
	}
	return out
}

// All replays share the tool deadline but each starts on a new page.
func replayPreviewTests(ctx context.Context, cfg engine.Config, saved []widgets.PreviewTest, files map[string]string, out *assistant.ToolOutput) error {
	for i, test := range saved {
		in := previewCheck{Expect: test.Expect, Files: files}
		for _, input := range test.Steps {
			step := previewStep{Click: input.Click, Key: input.Key, Wait: input.Wait}
			if err := step.validate(cfg); err != nil {
				return err
			}
			in.Steps = append(in.Steps, step)
		}
		result, err := runPreviewCheck(ctx, cfg, in)
		if err != nil {
			return err
		}
		if result.IsError {
			out.IsError = true
			out.Summary = i18n.T("assistant_preview.regression", "Saved app test failed")
			details, _ := json.Marshal(test)
			out.Parts = append(out.Parts, assistant.Part{Kind: assistant.PartText, Text: fmt.Sprintf("Saved test %d failed. ", i+1) + assistant.WrapUntrusted("saved-test", string(details))}, result.Parts[0])
		} else {
			out.Parts = append(out.Parts, assistant.Part{Kind: assistant.PartText, Text: fmt.Sprintf("Saved test %d passed.", i+1)})
		}
	}
	if len(saved) > 0 && !out.IsError {
		out.Summary = i18n.T("assistant_preview.passed", "Preview and saved tests passed")
	}
	return nil
}

// No live tab, input queue, storage or console is shared with the user.
func runPreviewCheck(ctx context.Context, cfg engine.Config, in previewCheck) (assistant.ToolOutput, error) {
	var mu sync.Mutex
	var messages []string
	cfg.OnConsole = func(level, msg string) {
		if level != "error" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if len(messages) < 6 {
			msg = strings.ReplaceAll(msg, cfg.InlinePreviewURL, "preview.html")
			msg = previewScriptLocations(msg, in.Files)
			messages = append(messages, oneLine(msg, 320))
		}
	}
	p := engine.NewPage(cfg)
	defer p.Close()
	generation := p.AgentGeneration()
	p.Navigate(cfg.InlinePreviewURL)
	// Animation loops may never become idle. Wait for the document instead.
	for {
		var loaded bool
		if !p.Do(ctx, func(d *engine.Doc) {
			info := d.AgentInfo()
			loaded = p.AgentGeneration() > generation && !info.Loading && !info.ErrorPage
		}) {
			if ctx.Err() != nil {
				return assistant.ToolOutput{}, ctx.Err()
			}
			return assistant.ToolOutput{}, errors.New("preview did not load")
		}
		if loaded {
			break
		}
		select {
		case <-ctx.Done():
			return assistant.ToolOutput{}, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	var report strings.Builder
	fmt.Fprintf(&report, "Viewport %dx%d\n", cfg.Width, cfg.Height)
	var last string
	failed := false
	for i := 0; i <= len(in.Steps); i++ {
		if i > 0 {
			step := in.Steps[i-1]
			if err := step.send(ctx, p, cfg); err != nil {
				fmt.Fprintf(&report, "Step %d failed: %v\n", i, err)
				failed = true
				break
			}
			select {
			case <-ctx.Done():
				return assistant.ToolOutput{}, ctx.Err()
			case <-time.After(time.Duration(max(60, step.Wait)) * time.Millisecond):
			}
		}
		// An action may start an animation (for example, a projectile
		// in flight). Observe its result without repeating the action.
		var state string
		poll := i > 0 && i == len(in.Steps) && in.Expect != "" && in.Steps[i-1].Wait == 0
		deadline := time.Now().Add(time.Second)
		for {
			if !p.Do(ctx, func(d *engine.Doc) {
				info := d.AgentInfo()
				snap := d.AgentSnapshot(engine.AgentSnapshotOptions{ViewportOnly: true, MaxNodes: 100, MaxChars: 2000})
				state = oneLine(info.Title, 120) + "\n" + snap.Text
			}) {
				return assistant.ToolOutput{}, errors.New("preview inspection timed out")
			}
			if !poll || strings.Contains(state, in.Expect) || !time.Now().Before(deadline) {
				break
			}
			select {
			case <-ctx.Done():
				return assistant.ToolOutput{}, ctx.Err()
			case <-time.After(60 * time.Millisecond):
			}
		}
		if i > 0 && state == last {
			fmt.Fprintf(&report, "Step %d: title and outline unchanged\n", i)
		} else {
			fmt.Fprintf(&report, "Step %d: %s\n", i, state)
		}
		last = state
	}
	if in.Expect != "" && !failed {
		if strings.Contains(last, in.Expect) {
			report.WriteString("Expected text found\n")
		} else {
			failed = true
			report.WriteString("Expected text absent from final title and outline\n")
		}
	}
	var pic *assistant.Image
	if in.Screenshot {
		img, err := p.Snapshot(false)
		if err != nil {
			return assistant.ToolOutput{}, err
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			return assistant.ToolOutput{}, err
		}
		pic = &assistant.Image{MIME: "image/jpeg", Data: buf.Bytes()}
	}
	if ctx.Err() != nil {
		return assistant.ToolOutput{}, ctx.Err()
	}
	mu.Lock()
	for _, msg := range messages {
		fmt.Fprintf(&report, "Console error: %s\n", msg)
		failed = true
	}
	mu.Unlock()
	summary := i18n.T("assistant_preview.checked", "Preview test completed")
	if failed {
		summary = i18n.T("assistant_preview.failed", "Preview test found a problem")
	}
	parts := []assistant.Part{{Kind: assistant.PartText, Text: assistant.WrapUntrusted("offline-preview", report.String())}}
	if pic != nil {
		parts = append(parts, assistant.Part{Kind: assistant.PartImage, Image: pic})
	}
	return assistant.ToolOutput{Summary: summary, Parts: parts, IsError: failed}, nil
}

func (s previewStep) validate(cfg engine.Config) error {
	actions := 0
	for _, yes := range []bool{s.Click != "", s.Key != "", s.X != nil || s.Y != nil} {
		if yes {
			actions++
		}
	}
	if actions > 1 || actions == 0 && s.Wait == 0 || s.Wait < 0 || s.Wait > 1000 || len(s.Click) > 256 {
		return errors.New("use one input per step and wait at most 1000 ms")
	}
	if (s.X == nil) != (s.Y == nil) {
		return errors.New("provide both x and y")
	}
	if s.X != nil && (*s.X < 0 || *s.Y < 0 || *s.X >= cfg.Width || *s.Y >= cfg.Height) {
		return errors.New("point outside viewport")
	}
	switch s.Key {
	case "", "Space", "Enter", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown":
		return nil
	default:
		return errors.New("unsupported key")
	}
}

func (s previewStep) send(ctx context.Context, p *engine.Page, cfg engine.Config) error {
	if s.Key != "" {
		key := s.Key
		if key == "Space" {
			key = " "
		}
		for _, down := range []bool{true, false} {
			p.SendInput(platform.KeyEvent{Key: key, Code: s.Key, Down: down})
		}
		return nil
	}
	var x, y int
	if s.Click != "" {
		var hit bool
		if !p.Do(ctx, func(d *engine.Doc) {
			nodes, err := d.AgentQuery(s.Click, 2)
			if err != nil || len(nodes) != 1 {
				return
			}
			e := d.AgentElement(nodes[0])
			if !e.Visible || !e.Enabled || !e.InViewport {
				return
			}
			r := e.Rect
			x, y = int(r.X()+r.W()/2), int(r.Y()+r.H()/2)
			target := d.AgentHitTest(float64(x), float64(y))
			hit = target != nil && nodes[0].Contains(target)
		}) || !hit {
			return errors.New("selector must match one visible, enabled control with an unobstructed center")
		}
	} else if s.X != nil {
		x, y = *s.X, *s.Y
	} else {
		return nil // wait only
	}
	if x < 0 || y < 0 || x >= cfg.Width || y >= cfg.Height {
		return errors.New("point outside viewport")
	}
	for _, kind := range []platform.MouseKind{platform.MouseDown, platform.MouseUp} {
		p.SendInput(platform.MouseEvent{Kind: kind, X: x, Y: y, Button: platform.ButtonLeft})
	}
	return nil
}
