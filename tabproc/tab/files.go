package tab

import (
	"browser/engine"
	"browser/gfx/text"
	"browser/media"
	"browser/media/codec/video"
	"browser/media/codec/video/av1"
	"browser/media/codec/video/hw"
	"browser/media/codec/video/vp9"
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
	startGC() // gc.go: before lockdown, while memory and CPU counts are readable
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
	if err := prepareGPU(c); err != nil {
		return err
	}
	// Policy is immutable for this process. No helper proxies are installed
	// in helper invocations; these are the real platform backends.
	if c.Caps&sandbox.GPU != 0 {
		engine.SetGPUMode(nil, engine.GPUModeAll)
	} else {
		engine.SetGPUMode(nil, engine.GPUModeOff)
	}
	if c.Caps&(sandbox.VideoDecode|sandbox.VideoEncode) != 0 {
		engine.SetHWVideoMode(nil, engine.HWVideoAll)
		hw.SetFallback(media.CodecVP9, func(o video.Options) video.Decoder { return vp9.New(o) })
		hw.SetFallback(media.CodecAV1, func(o video.Options) video.Decoder { return av1.New(o) })
		hw.Install()
	} else {
		engine.SetHWVideoMode(nil, engine.HWVideoOff)
	}
	return nil
}
