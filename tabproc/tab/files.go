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

// prepare runs before the sandbox locks down. The font database scans
// the directories the sandbox lets the tab read (c.FontDirs: the user's
// fonts too, which the tab, without HOME, could not find). In a sandbox
// that will refuse every file open (Android), the fonts are indexed now
// and their files kept open, so that pages can still load faces.
func prepare(c *sandbox.Child) error {
	var db *text.FontDB
	if c.FontDirs != nil {
		db = text.NewFontDBDirs(c.FontDirs)
	} else if c.NoFiles {
		db = text.NewFontDB()
	}
	if db != nil && c.NoFiles {
		db.KeepFontFilesOpen()
	}
	fonts = db
	return nil
}
