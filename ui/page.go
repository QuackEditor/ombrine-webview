package ui

import (
	"context"
	"image"
	"time"

	"browser/a11y"
	"browser/engine"
	"browser/platform"
	"browser/profile"
)

// Page is the page a tab shows, as the browser drives it: an in-process
// *engine.Page today, later also a page in a sandboxed tab process
// (tabproc/host; docs/tab-isolation.md). It lists the engine.Page
// methods the UI calls on a tab's page; features that need the
// in-process page itself (the inspector, the agent recorder, printing,
// saving, translation, the accessibility tree, the context menu's
// image copy) get it from enginePage and are unavailable without one.
type Page interface {
	AgentGeneration() uint64
	AllowSelection()
	Back()
	Busy() time.Duration
	CaptureState() engine.CaptureState
	Close()
	ConfirmClose(done func(ok bool))
	ContentBlockLogID() uint64
	ContentBlocking() (blocked int, enabled, active bool)
	ContextCommand(id uint64, cmd, arg string)
	ContextImage(id uint64, fn func(*image.RGBA))
	ContextInspect(id uint64, fn func(ref string))
	DesktopSite() bool
	Do(ctx context.Context, fn func(d *engine.Doc)) bool
	DoubleTapZoom(x, y float64)
	ExternalDrag(e platform.DragEvent)
	Find(query string, opts engine.FindOptions)
	Forward()
	GoToOffset(delta int)
	HoldTouchScroll() func()
	JavaScriptNeeded() bool
	JavaScriptTier() (tier profile.JSTier, scripts int, known bool)
	LayoutPending() bool
	MayPromptOnClose() bool
	MemoryWeight() int64
	Navigate(u string)
	NavigateFrom(rawURL, initiator string)
	NavigateNewTab(r engine.NewTabRequest)
	NavigateRestore(rawURL string, scrollX, scrollY float64)
	PDFZoom() (float64, bool)
	PDFZoomStep(dir int)
	PageScale() (scale, minScale, maxScale float64)
	PickerCommit(filter string)
	PickerEnd()
	PickerHover(x, y int, fn func(engine.PickInfo))
	PickerParent(delta int, fn func(engine.PickInfo))
	PickerPreview(filter string, hide bool, fn func(engine.PickInfo))
	PickerSelect(x, y int, fn func(engine.PickInfo))
	PickerSheetDone(id uint64, value string)
	PickerUnlockScroll()
	PickerUnzap(fn func(bool))
	PickerZap(x, y int, fn func(bool))
	PinchEnd()
	PinchZoom(scaleDelta, fx, fy float64)
	ReadFrame(fn func(img *image.RGBA, changed image.Rectangle))
	ReaderState() engine.ReaderState
	RecheckSpelling()
	RefreshPasswordState()
	Reload()
	ReloadForSetting(reason engine.ReloadNoticeReason)
	ResponsivePreview() (w, h int, touch bool)
	RestoreDiscard(entries []engine.SessionEntry, current int, s engine.DiscardState, apply func(*engine.Doc))
	RestoreHistoryAt(entries []engine.SessionEntry, current int, scrollX, scrollY float64)
	RevealFocusedEditable()
	SavePDFViewer() bool
	ScreenChanged()
	SelectInspectedElement(id string, target *engine.Page, generation uint64, ref string)
	SelectSheetDone(id uint64, picked []int)
	SelectedText(max int, fn func(string))
	SendInput(ev platform.Event)
	SendTouch(ev platform.TouchEvent, panning bool) <-chan engine.TouchAck
	SendZoomWheel(e platform.WheelEvent, done func(canceled bool))
	SessionHistoryNow() (entries []engine.SessionEntry, current int)
	SetAccessibility(m *a11y.Mirror)
	SetCaretBrowsing(on bool)
	SetDesktopSite(on bool)
	SetDisplayScale(scale float64)
	SetForcedDark(on bool)
	SetFullscreenState(on bool)
	SetPointerLockState(on bool)
	SetMediaPrefs(m engine.MediaPrefs)
	SetPrefersDark(dark bool)
	SetSmoothScroll(on bool)
	SetVisible(visible bool)
	SetZoom(dpr float64)
	ShowsPDFViewer() bool
	Stop()
	StopCapture()
	StopDisplayCapture()
	StopFind(selectActive bool)
	StopMediaCapture()
	StopOutOfMemory()
	StopScript()
	Tap(x, y int, mods platform.Mods)
	ToggleReader()
	TouchLongPress(x, y int, mods platform.Mods) <-chan engine.TouchPress
	TouchPanImmediate() bool
	TouchScroll(x, y int, dx, dy float64)
	TouchSelectionClear(collapse bool)
	TouchSelectionCommand(cmd string)
	TouchSelectionMove(handle int, x, y int, begin bool)
	TranslateInfo(fn func(engine.TranslatePageInfo))
	TrimMemory(images bool)
}

var _ Page = (*engine.Page)(nil)

// enginePage returns the in-process engine page behind p, or nil (no
// page, or a page in another process).
func enginePage(p Page) *engine.Page {
	ep, _ := p.(*engine.Page)
	return ep
}
