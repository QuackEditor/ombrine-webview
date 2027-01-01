package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"browser/platform"
)

func TestEmbeddedDocument(t *testing.T) {
	messages := make(chan string, 4)
	p := NewPage(Config{Width: 120, Height: 80, ScriptingEnabled: true, Embedded: &EmbeddedDocument{
		HTML:    `<button id="b">OK</button><script>postHostMessage(document.querySelector("#b").textContent)</script>`,
		Message: func(s string) { messages <- s },
	}})
	defer p.Close()
	for i := 0; i < 2; i++ {
		select {
		case msg := <-messages:
			if msg != "OK" {
				t.Fatal(msg)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("missing message", i)
		}
		if i == 0 {
			p.Navigate("about:blank")
			p.Eval(`postHostMessage(document.querySelector("#b").textContent)`)
		}
	}
}

func TestEmbeddedOverlayScrollbars(t *testing.T) {
	messages := make(chan string, 1)
	scroll := make(chan ScrollIndicator, 8)
	p := NewPage(Config{Width: 320, Height: 240, ScriptingEnabled: true, OverlayScrollbars: true,
		OnScrollIndicator: func(s ScrollIndicator) {
			select {
			case scroll <- s:
			default:
			}
		},
		Embedded: &EmbeddedDocument{
			HTML: `<!doctype html><div id="box" style="overflow:scroll;width:180px;height:80px"><div style="width:360px;height:400px"></div></div><div style="height:600px"></div><script>
 const b=document.getElementById("box")
 postHostMessage([innerWidth,document.documentElement.clientWidth,b.clientWidth,b.clientHeight].join(","))
 b.scrollTop=100
 </script>`, Message: func(s string) { messages <- s },
		}})
	defer p.Close()
	select {
	case msg := <-messages:
		if msg != "320,320,180,80" {
			t.Fatal(msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing dimensions")
	}
	select {
	case s := <-scroll:
		if s.Rect.Dx() != 180 || s.Rect.Dy() != 80 || s.V != [2]float64{0.25, 0.45} || s.H != [2]float64{0, 0.5} {
			t.Fatal(s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing indicator")
	}
}

func TestEmbeddedHostFocus(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p := NewPage(Config{Width: 240, Height: 120, ScriptingEnabled: true, Embedded: &EmbeddedDocument{
		HTML: `<form><textarea id="prompt">hello</textarea><input id="other"></form>
 <script>document.getElementById("prompt").focus()</script>`,
	}})
	defer p.Close()
	if err := p.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	check := func(focused bool, field string) {
		t.Helper()
		var blink bool
		if !p.do(ctx, "user-interaction", func(d *Doc) { blink = d.ds.caretVisible() }) {
			t.Fatal("waiting for focus")
		}
		got, err := p.AgentEval(ctx, `[document.hasFocus(),document.activeElement.id,document.activeElement.matches(':focus'),document.querySelector('form').matches(':focus-within')]`, nil, 1024)
		want := fmt.Sprintf("[%t,%q,%t,%t]", focused, field, focused, focused)
		if err != nil || got != want || blink != focused {
			t.Fatalf("focus = %s, blink = %t, want %s: %v", got, blink, want, err)
		}
	}
	check(false, "prompt")
	p.SendInput(platform.FocusEvent{Focused: true})
	check(true, "prompt")
	p.SendInput(platform.FocusEvent{Focused: false})
	check(false, "prompt")
	if _, err := p.AgentEval(ctx, `document.getElementById('other').focus()`, nil, 1024); err != nil {
		t.Fatal(err)
	}
	check(false, "other")
	p.SendInput(platform.FocusEvent{Focused: true})
	check(true, "other")
}

func TestEmbeddedResizePacing(t *testing.T) {
	p := &Page{cfg: Config{Embedded: &EmbeddedDocument{}}}
	for _, w := range []int{300, 400, 350} {
		p.SendInput(platform.ResizeEvent{W: w, H: 200})
	}
	p.SendInput(platform.FocusEvent{Focused: true})
	p.SendInput(platform.ResizeEvent{W: 500, H: 200})
	if p.queueLen() != 3 {
		t.Fatalf("queued %d tasks", p.queueLen())
	}
	for _, w := range []int{350, 350, 500} {
		task, _ := p.pop()
		task.fn()
		if p.devW != w {
			t.Fatalf("width %d, want %d", p.devW, w)
		}
	}
	p.sched.end, p.lastFrame = time.Now(), time.Now()
	p.sched.cost = time.Second
	p.SendInput(platform.ResizeEvent{W: 550, H: 200})
	if d := p.layoutDelay(); d != 0 {
		t.Fatalf("host resize delayed %v", d)
	}
	p.cur = &docState{parsing: true, start: time.Now()}
	if d := p.layoutDelay(); d != 0 {
		t.Fatalf("host resize during parsing delayed %v", d)
	}
	p.cur = nil
	p.hidden = true
	if p.layoutDelay() == 0 {
		t.Fatal("hidden page lost throttling")
	}
	p.hidden = false
	p.sched.resized = false
	if p.layoutDelay() == 0 {
		t.Fatal("ordinary frames lost throttling")
	}
}

// A page the host makes while its window is unfocused starts blurred.
func TestWindowBlurredConfig(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p := NewPage(Config{Width: 120, Height: 80, ScriptingEnabled: true, WindowBlurred: true})
	defer p.Close()
	p.Navigate("about:blank")
	if err := p.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := p.AgentEval(ctx, `document.hasFocus()`, nil, 64); err != nil || got != "false" {
		t.Fatalf("hasFocus in a blurred window = %s, %v", got, err)
	}
	p.SendInput(platform.FocusEvent{Focused: true})
	if got, err := p.AgentEval(ctx, `document.hasFocus()`, nil, 64); err != nil || got != "true" {
		t.Fatalf("hasFocus after the window took focus = %s, %v", got, err)
	}
}
