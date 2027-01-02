package tab

import (
	"browser/dom"
	"browser/engine"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
	"browser/webapi"
	"context"
	"encoding/binary"
	"sync/atomic"
	"time"
)

// Keep edits, selects and media live rather than transferring their private
// state. Bounded traversal also covers shadow roots and frames.
func discardTree(doc *dom.Document) bool {
	if doc == nil {
		return false
	}
	todo := []*dom.Node{doc.Root()}
	count := 0
	for len(todo) > 0 {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		count++
		if count > 200000 {
			return false
		}
		if _, ok := n.GetAttribute("contenteditable"); ok {
			return false
		}
		switch n.LocalName {
		case "input", "textarea":
			if n.ValueDirty() || n.IsHTMLElement("input") && (n.Checked() != n.DefaultChecked() || n.InputType() == "file" && len(webapi.InputFiles(n)) > 0) {
				return false
			}
		case "select", "audio", "video":
			return false
		}
		if s := n.ShadowRoot(); s != nil {
			todo = append(todo, s)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			todo = append(todo, c)
			if len(todo) > 200000 {
				return false
			}
		}
	}
	return true
}
func (t *tab) discard(p *engine.Page, m wire.Msg, r wire.Responder) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var sent atomic.Bool
		p.Do(ctx, func(d *engine.Doc) {
			if ctx.Err() != nil || d.DiscardHasHistoryState() || d.CaptureDiscard(true, discardTree) == nil || !discardTree(d.Document()) {
				return
			}
			x, y := d.Scroll()
			b := (proto.DiscardSnapshot{URL: d.URL(), ScrollX: x, ScrollY: y}).Encode()
			s := r.Stream()
			sent.Store(true)
			if _, err := s.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(b)))); err != nil {
				return
			}
			if _, err := s.Write(b); err != nil {
				return
			}
			// Hold the checked document stable until the browser takes the snapshot.
			select {
			case <-r.Canceled():
			case <-ctx.Done():
			case <-t.stop:
			}
			s.Close(nil)
		})
		if !sent.Load() {
			r.Error("document protected")
		}
	}()
}
