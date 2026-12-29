package engine

// document.open() on a document whose deferred scripts have not all run:
// HTML aborts the document's parser, and, as in Chromium, the scripts it
// held for the end of parsing go with it. They belong to the replaced
// content and must not run in the new one. DOMContentLoaded and load are
// then the new content's, and follow document.close(). (While the parser
// is still loading the document, open() is ignored.)

// documentReplaced is called as document.open() empties the document.
func (ds *docState) documentReplaced() {
	if !ds.parseDone || ds.dclFired || ds.loadFired || ds.unloaded {
		return // loading still, done or stopped: nothing is left to run
	}
	ds.reopened = true
	clear(ds.deferred)
	ds.deferred = nil
	ds.forgetSheetWait()
}

// replacementClosed runs "the end" for the content that replaced the
// document before its DOMContentLoaded.
func (ds *docState) replacementClosed() {
	ds.reopened = false
	ds.setReadyState("interactive")
	ds.post("dom manipulation", ds.runDeferred)
}
