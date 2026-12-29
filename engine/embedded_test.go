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
