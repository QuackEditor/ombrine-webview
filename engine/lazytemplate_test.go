package engine

import (
	"io"
	"testing"
)

// Every internal page template parses (they parse on first use).
func TestLazyTemplatesParse(t *testing.T) {
	if len(allLazyTemplates) < 40 {
		t.Fatalf("only %d lazy templates registered", len(allLazyTemplates))
	}
	for _, l := range allLazyTemplates {
		l.get()
	}
}

// A template built from a shared base still builds after the base has
// executed (html/template forbids cloning it then).
func TestLazyTemplateCloneAfterExecute(t *testing.T) {
	if err := internalTemplates.ExecuteTemplate(io.Discard, "head", nil); err != nil {
		t.Log(err) // executed is what matters, even partly
	}
	c, err := internalTemplates.Clone()
	if err != nil || c == nil {
		t.Fatal(err)
	}
	if _, err := c.Parse(`{{define "x"}}x{{end}}`); err != nil {
		t.Fatal(err)
	}
}
