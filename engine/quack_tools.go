//go:build quack

package engine

import (
	"errors"
	"image"
	"time"

	"browser/dom"
	"browser/gfx"
	"browser/internal/geom"
	"browser/js"
	"browser/platform"
	"browser/profile"
)

// WebViews always use graphical layout and host-supplied fonts.
const textModeCSS = ""

type textTall struct{}

func (*docState) textModeInit() {}
func (*Page) textFrame()        {}

// Browser error pages and their offline game are unavailable.
const deepRunCSS = ""

type deepRunHost struct{}

func LoadDeepRunBest(*profile.Profile) int                      { return 0 }
func deepRunSectionHTML(bool, int, bool) string                 { return "" }
func (*docState) attachDeepRun()                                {}
func (*deepRunHost) close()                                     {}
func (*deepRunHost) canvas(*dom.Node) (*image.RGBA, bool)       { return nil, false }
func (*deepRunHost) setHidden(bool)                             {}
func (*deepRunHost) setReducedMotion(bool)                      {}
func (*deepRunHost) onClick(*dom.Node) bool                     { return false }
func (*deepRunHost) onTouchStart(*dom.Node) bool                { return false }
func (*deepRunHost) onMouseDown(*dom.Node) bool                 { return false }
func (*deepRunHost) onCanvasClick(*dom.Node, *MouseDetail) bool { return false }
func (*deepRunHost) onKey(*dom.Node, platform.KeyEvent) bool    { return false }
func (*deepRunHost) nextWake(time.Time) (time.Duration, bool)   { return 0, false }
func (*deepRunHost) due(time.Time) bool                         { return false }
func (*deepRunHost) stepAndPaint(time.Time)                     {}

// The embedded engine has no inspector, recorder or responsive preview.
// Only the hooks referenced by shared page, input and paint code remain.
type InspectHost interface{}
type inspectDoc struct{ gc struct{ last time.Time } }
type inspectProfile struct{}
type inspectMark struct{}
type inspectSourceLog struct {
	bytes   int
	entries []struct{ Name string }
}
type inspectPaintLog struct{ next struct{ fallback string } }
type responsiveViewport struct {
	owner                     *struct{ gen uint64 }
	winW, winH, width, height int
	touch                     bool
}

func (*Page) inspectSpan(string) func()                     { return nil }
func (*Page) leaveInspectProfile()                          {}
func (*Page) fitResponsive()                                {}
func (*Page) restoreResponsive()                            {}
func (*Page) responsiveTouchChanged(bool)                   {}
func (*docState) responsiveTouch() bool                     { return false }
func (*docState) inspectInit()                              {}
func (*docState) inspectHover(*dom.Node)                    {}
func (*docState) clearInspectHover()                        {}
func (*docState) inspectMarkRect() geom.Rect                { return geom.Rect{} }
func (*docState) inspectItemSignature() uint64              { return 0 }
func (*docState) paintInspectMark(*gfx.Canvas)              {}
func (*docState) beginInspectPaint()                        {}
func (*docState) rememberSource(string, string, bool, bool) {}
func (*inspectPaintLog) regions([]image.Rectangle, int)     {}
func (*inspectPaintLog) present(int, int)                   {}
func (*inspectDoc) clearDebug()                             {}
func (*inspectDoc) clearProfile()                           {}
func (*inspectDoc) clearResponsive()                        {}

type inspectDebugClock struct{ resumed chan struct{} }
type inspectDebug struct {
	gen     uint64
	url     string
	session disabledSession
}
type disabledSession struct{}

func (disabledSession) IsPaused() bool                                                 { return false }
func (disabledSession) Stop()                                                          {}
func (*Page) inspectClock() inspectDebugClock                                          { return inspectDebugClock{} }
func (*Page) releaseDebugger()                                                         {}
func (*Page) restoreReloadDebugger(*inspectDebug)                                      {}
func (*Page) browserReload(*inspectDebug)                                              {}
func (*inspectDebug) armedForReload() bool                                             { return false }
func (*inspectDebug) canReload(*docState) bool                                         { return false }
func (*inspectDebug) rebind(*docState)                                                 {}
func (*Page) captureConsole(AgentObserver, *docState, string, string, []js.Value) bool { return false }
func inspectEvalValue(_ *js.Runtime, _ js.Value, _ int, send func(agentEvalResult)) {
	send(agentEvalResult{err: errors.New("inspector disabled")})
}
