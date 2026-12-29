package engine

import (
	"strings"
	"time"

	"browser/css"
	"browser/dom"
)

// Script-blocking style sheets (HTML "has a style sheet that is blocking
// scripts"): the pending sheets of the document's parser-created <link>
// elements whose media matches, and the sheets those and parser-created
// <style> elements @import. Parser-inserted classic scripts wait for them
// (waitForSheets), and so does each deferred or module script before it
// runs once parsing has finished (holdForSheets). Async and
// script-inserted scripts do not.

// sheetBlockTimeout bounds both waits. A sheet that has not arrived by
// then is given up on (HTML allows that at any time): it, and what it
// @imports, holds no further script back.
var sheetBlockTimeout = 10 * time.Second

// maxParserStyles bounds the <style> elements remembered until the next
// script; the @imports of further ones do not block scripts.
const maxParserStyles = 4096

// sheetOwner is what makes an @import script-blocking: a script-blocking
// <link> load, or a parser-created <style> element. The zero value blocks
// nothing.
type sheetOwner struct {
	link  *sheetLoad
	style *dom.Node
	sheet *css.Stylesheet // of style, as it was when the @import was read
}

// noteParserStyle remembers a parser-created <style> element.
func (ds *docState) noteParserStyle(n *dom.Node) {
	if n.ParserInserted() && !ds.parseDone && len(ds.parserStyles) < maxParserStyles {
		ds.parserStyles = append(ds.parserStyles, n)
	}
}

// sheetsAwaited reports whether a script can still wait for a style
// sheet: the parser is running, or deferred scripts are left. Pending
// sheets are listed in ds.blocking only then.
func (ds *docState) sheetsAwaited() bool { return !ds.parseDone || len(ds.deferred) > 0 }

// forgetSheetWait drops the wait state of the document.
func (ds *docState) forgetSheetWait() {
	ds.parserStyles, ds.blocking, ds.blockingAt, ds.sheetsDead = nil, nil, 0, 0
	ds.styleImports = nil
	ds.sheetWait, ds.sheetTimer, ds.sheetWaitEnded, ds.sheetResumeQueued = false, false, false, false
	ds.sheetWaitGen++
}

// listImport adds a script-blocking @import to the pending sheets.
func (ds *docState) listImport(sl *sheetLoad) {
	ds.blocking = append(ds.blocking, sl)
	if n := sl.owner.style; n != nil {
		if ds.styleImports == nil {
			ds.styleImports = map[*dom.Node][]*sheetLoad{}
		}
		ds.styleImports[n] = append(ds.styleImports[n], sl)
	}
}

// sheetDone is called when a sheet was applied, or its <link> was removed
// or given another one. The entries done with leave ds.blocking once they
// may be half of it, so the list does not grow with the changes made.
func (ds *docState) sheetDone() {
	ds.sheetsDead++
	if len(ds.blocking) > 0 && ds.sheetsDead*2 >= len(ds.blocking) {
		ds.scriptSheets()
	}
}

// startStyleImports starts the @import fetches of the <style> elements the
// parser has closed since the last call: the scan styleChanged posts
// cannot run before a script that the parser is about to execute. Each
// element is looked at once, and only its own sheet is parsed.
func (ds *docState) startStyleImports() {
	if len(ds.parserStyles) == 0 {
		return
	}
	keep := ds.parserStyles[:0]
	for _, n := range ds.parserStyles {
		if ds.parser != nil && !ds.parseDone && ds.parser.IsOpen(n) {
			keep = append(keep, n)
			continue
		}
		ds.sheetWork++
		ds.startBlockingImports(n)
	}
	clear(ds.parserStyles[len(keep):])
	ds.parserStyles = keep
}

// startBlockingImports starts the script-blocking @imports of the
// parser-created <style> element n, if it contributes any: it is in the
// document tree and its media matches.
func (ds *docState) startBlockingImports(n *dom.Node) {
	if ds.unloaded || ds.res == nil || !mayImport(n.TextContent()) {
		return
	}
	if m := linkMedia(n); m != "" && !ds.mediaMatches(m) {
		return
	}
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	if root != &ds.doc.Node {
		return // removed, or in a shadow tree
	}
	ds.flushOpenStyles()
	if sheet := ds.res.StyleElementSheet(n); sheet != nil && len(sheet.Imports) > 0 {
		ds.loadImports(sheet, 1, nil, sheetOwner{style: n, sheet: sheet})
	}
}

// mayImport reports whether css text may hold an @import rule (the
// keyword may be written with escapes).
func mayImport(text string) bool {
	for {
		i := strings.IndexByte(text, '@')
		if i < 0 {
			return false
		}
		text = text[i+1:]
		if len(text) >= 6 && strings.EqualFold(text[:6], "import") {
			return true
		}
		text = strings.TrimLeft(text, "IMPORTimport")
		if strings.HasPrefix(text, `\`) {
			return true
		}
	}
}

// sheetBlocks reports whether the listed load sl is blocking scripts, and
// whether it is done with and never will again. A sheet whose <link> or
// <style> was removed, disabled or given another sheet does not block.
func (ds *docState) sheetBlocks(sl *sheetLoad) (blocks, done bool) {
	ds.sheetWork++
	if sl.applied || sl.gaveUp {
		return false, true
	}
	link := sl.link
	l := sl.owner.link
	if l != nil {
		link = l.link
	}
	if link != nil {
		if l == nil {
			l = sl
		}
		if ds.sheets[link] != l {
			return false, true // removed or loading something else
		}
	}
	if l != nil && l.sheet != nil && l.sheet.Disabled {
		return false, false
	}
	if n := sl.owner.style; n != nil && (!n.IsConnected() || sl.owner.sheet.Disabled) {
		return false, false
	}
	// media changed since: a sheet whose media no longer matches does not
	// block (only parsed when there is a media attribute)
	if link != nil {
		if m := linkMedia(link); m != "" && !ds.mediaMatches(m) {
			return false, false
		}
	}
	if n := sl.owner.style; n != nil {
		if m := linkMedia(n); m != "" && !ds.mediaMatches(m) {
			return false, false
		}
	}
	return true, false
}

// scriptSheets returns the pending loads of the style sheets that are
// blocking scripts, forgetting those that are done with.
func (ds *docState) scriptSheets() []*sheetLoad {
	var out []*sheetLoad
	keep := ds.blocking[:0]
	for _, sl := range ds.blocking {
		blocks, done := ds.sheetBlocks(sl)
		if !done {
			keep = append(keep, sl)
		}
		if blocks {
			out = append(out, sl)
		}
	}
	clear(ds.blocking[len(keep):])
	ds.blocking, ds.blockingAt, ds.sheetsDead = keep, 0, 0
	if len(keep) == 0 {
		ds.styleImports = nil
	}
	return out
}

// sheetsBlock reports whether any style sheet is blocking scripts. It
// starts at the one found last time, so asking after each of many loads
// does not go through all of them again.
func (ds *docState) sheetsBlock() bool {
	for range ds.blocking {
		if ds.blockingAt >= len(ds.blocking) {
			ds.blockingAt = 0
		}
		if blocks, _ := ds.sheetBlocks(ds.blocking[ds.blockingAt]); blocks {
			return true
		}
		ds.blockingAt++
	}
	return false
}

// giveUpSheets stops the pending sheets from blocking scripts.
func (ds *docState) giveUpSheets() {
	for _, sl := range ds.scriptSheets() {
		sl.gaveUp = true
	}
	ds.scriptSheets() // takes them off the list
}

// styleReplaced is called when the children of a <style> element change:
// the @imports read from its earlier text no longer block scripts.
func (ds *docState) styleReplaced(n *dom.Node) {
	loads := ds.styleImports[n]
	if len(loads) == 0 {
		return
	}
	delete(ds.styleImports, n)
	for _, sl := range loads {
		ds.sheetWork++
		sl.gaveUp = true
	}
	ds.sheetsDead += len(loads) - 1
	ds.sheetDone()
	ds.sheetsSettled()
}

// SheetDisabledChanged is called by webapi when a style sheet was enabled
// or disabled.
func (h *host) SheetDisabledChanged() { h.ds.sheetsSettled() }

// waitForSheets blocks until no style sheet is blocking scripts (bounded
// by sheetBlockTimeout), applying the sheets as they arrive. It is used
// for parser-inserted classic scripts.
func (ds *docState) waitForSheets() {
	ds.startStyleImports()
	deadline := time.Now().Add(sheetBlockTimeout)
	// each round applies every sheet seen, which can only add the sheets
	// they @import: the rounds end at maxImportDepth
	for round := 0; round <= maxImportDepth+1 && !ds.unloaded; round++ {
		pending := ds.scriptSheets()
		if len(pending) == 0 {
			return
		}
		for _, sl := range pending {
			// the load event of an earlier one may have taken it away
			if blocks, _ := ds.sheetBlocks(sl); !blocks {
				continue
			}
			d := time.Until(deadline)
			if d <= 0 || !ds.waitBlocking(sl.fut, d) {
				// (the wait also ends when the script it is in is interrupted)
				if !time.Now().Before(deadline) {
					ds.giveUpSheets()
				}
				return
			}
			ds.applySheet(sl)
		}
	}
}

// holdForSheets reports whether the next deferred script has to wait for
// script-blocking style sheets. It does not block the event loop:
// runDeferred is called again when the last of them is in (sheetsSettled),
// or once for the document after sheetBlockTimeout or when loading is
// stopped.
func (ds *docState) holdForSheets() bool {
	ds.startStyleImports()
	if ds.sheetWaitEnded || ds.ctx.Err() != nil || !ds.sheetsBlock() {
		ds.sheetWait = false
		return false
	}
	ds.sheetWait = true
	if !ds.sheetTimer {
		ds.sheetTimer = true
		t := time.NewTimer(sheetBlockTimeout)
		ctx, gen := ds.ctx, ds.sheetWaitGen
		go func() {
			defer t.Stop()
			select {
			case <-t.C:
			case <-ctx.Done(): // Stop: no more sheets are coming
			}
			ds.post("networking", func() {
				if gen != ds.sheetWaitGen {
					return // the document was replaced
				}
				ds.giveUpSheets()
				ds.sheetWaitEnded = true
				ds.resumeDeferred()
			})
		}()
	}
	return true
}

// sheetsSettled resumes the deferred scripts once nothing blocks them. It
// is called whenever a sheet load ends or its element goes away, and
// queues one task at most.
func (ds *docState) sheetsSettled() {
	if ds.sheetWait && !ds.sheetResumeQueued && !ds.sheetsBlock() {
		ds.sheetResumeQueued = ds.post("networking", func() {
			ds.sheetResumeQueued = false
			ds.resumeDeferred()
		})
	}
}

func (ds *docState) resumeDeferred() {
	if ds.sheetWait {
		ds.sheetWait = false
		ds.runDeferred()
	}
}
