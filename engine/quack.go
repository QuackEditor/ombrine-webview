//go:build quack

package engine

import (
	"browser/dom"
	"browser/profile"
)

func setVideoAccountant()  {}
func setMediaLimits(int64) {}

// No media controls, playback, capture or hardware video in extension panels.
type MediaSession struct{}
type mediaSessions struct{}

func (*Page) reportMediaSession()        {}
func (*Page) mediaSessionGone(*docState) {}

type MediaMenu struct{}
type internalMedia struct{}
type pageHWV struct{}
type HWVideoPrompt struct{}
type pageCapture struct{ docs map[*docState]*docPerm }

func (*internalMedia) close()                                       {}
func (*Page) rtcEnabled() bool                                      { return false }
func (*Page) captureVisible(bool)                                   {}
func (*Page) captureClose()                                         {}
func (*Page) captureDocGone(*docState)                              {}
func (*Page) hwvDocGone(*docState)                                  {}
func (*Page) captureBFBlockers(*docState) []string                  { return nil }
func (*Page) CaptureState() CaptureState                            { return CaptureState{} }
func untrackHWVPage(*Page)                                          {}
func mediaMenuFor(*dom.Node) (*MediaMenu, *dom.Node)                { return nil, nil }
func mediaAncestor(*dom.Node) *dom.Node                             { return nil }
func (*docState) mediaMenuCommand(*dom.Node, string) bool           { return false }
func (*docState) mediaHoverChanged(*dom.Node, *dom.Node)            {}
func (*docState) mediaPointerMove(*dom.Node, *MouseDetail)          {}
func (*docState) mediaPress(*dom.Node, *MouseDetail) bool           { return false }
func (*docState) mediaRelease(bool)                                 {}
func (*docState) mediaClick(*dom.Node, *MouseDetail) bool           { return false }
func (*docState) mediaKey(*dom.Node, string, bool, bool, bool) bool { return false }

type geoDocument struct{}
type AutoplayMode string

func (*Page) tabCaptured() bool                                                { return false }
func (*Page) locationBlocked() bool                                            { return true }
func mediaPermChanged(*profile.PrefStore, string, [numPermFeatures]bool, bool) {}

type rtcEnvironment struct{}
