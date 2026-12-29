package tab

import (
	"browser/gfx/text"
	"browser/platform/sandbox"
	"browser/tabproc"
)

func init() { tabproc.SetPrepare(prepare) }

// fonts is the tab's font database when it was prepared before lockdown
// (nil: the engine's own, which opens font files when it needs them).
var fonts *text.FontDB

// prepare runs before the sandbox locks down. In a sandbox that will
// refuse every file open (Android), the system fonts are indexed now and
// their files kept open, so that pages can still load faces.
func prepare(c *sandbox.Child) error {
	if !c.NoFiles {
		return nil
	}
	db := text.NewFontDB()
	db.KeepFontFilesOpen()
	fonts = db
	return nil
}
