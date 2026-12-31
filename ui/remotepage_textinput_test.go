package ui

import (
	"testing"

	"browser/tabproc/host"
)

// A sheet's answer reaches only the tab process that asked for it, once.
func TestRemoteSheetHandles(t *testing.T) {
	p := &remotePage{}
	a := &host.Tab{}
	h := p.sheetHandle(a, 1)
	if _, _, ok := p.sheetTarget(h); ok {
		t.Fatal("answer routed to a process that is not the page's")
	}
	h2 := p.sheetHandle(a, 1)
	if h2 == h {
		t.Fatal("handles repeat")
	}
	if _, _, ok := p.sheetTarget(h); ok {
		t.Fatal("an old handle answered")
	}
	p.tab = a
	if tt, id, ok := p.sheetTarget(h2); !ok || tt != a || id != 1 {
		t.Fatal("the current process's answer refused")
	}
	if _, _, ok := p.sheetTarget(h2); ok {
		t.Fatal("answered twice")
	}
}
