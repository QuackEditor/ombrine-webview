package engine

import (
	"testing"
	"time"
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
