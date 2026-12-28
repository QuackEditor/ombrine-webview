// Code generated from Page (page.go); the methods remotepage.go does not
// implement: not available for a page in a tab process yet.

package ui

import (
	"browser/a11y"
	"browser/engine"
	"browser/platform"
	"browser/profile"
	"context"
	"time"
)

func (p *remotePage) AgentGeneration() (r0 uint64) { return }

func (p *remotePage) AllowSelection() {}

func (p *remotePage) Busy() (r0 time.Duration) { return }

func (p *remotePage) CaptureState() (r0 engine.CaptureState) { return }

func (p *remotePage) ContentBlockLogID() (r0 uint64) { return }

func (p *remotePage) ContentBlocking() (blocked int, enabled, active bool) { return }

func (p *remotePage) ContextCommand(id uint64, cmd, arg string) {}

func (p *remotePage) DesktopSite() (r0 bool) { return }

func (p *remotePage) Do(ctx context.Context, fn func(d *engine.Doc)) (r0 bool) { return }

func (p *remotePage) DoubleTapZoom(x, y float64) {}

func (p *remotePage) ExternalDrag(e platform.DragEvent) {}

func (p *remotePage) JavaScriptNeeded() (r0 bool) { return }

func (p *remotePage) JavaScriptTier() (tier profile.JSTier, scripts int, known bool) { return }

func (p *remotePage) LayoutPending() (r0 bool) { return }

func (p *remotePage) MayPromptOnClose() (r0 bool) { return }

func (p *remotePage) MemoryWeight() (r0 int64) { return }

func (p *remotePage) PDFZoom() (r0 float64, r1 bool) { return }

func (p *remotePage) PDFZoomStep(dir int) {}

func (p *remotePage) PageScale() (scale, minScale, maxScale float64) { return }

func (p *remotePage) PickerCommit(filter string) {}

func (p *remotePage) PickerEnd() {}

func (p *remotePage) PickerSheetDone(id uint64, value string) {}

func (p *remotePage) PickerUnlockScroll() {}

func (p *remotePage) PinchEnd() {}

func (p *remotePage) PinchZoom(scaleDelta, fx, fy float64) {}

func (p *remotePage) ReaderState() (r0 engine.ReaderState) { return }

func (p *remotePage) RecheckSpelling() {}

func (p *remotePage) RefreshPasswordState() {}

func (p *remotePage) ResponsivePreview() (w, h int, touch bool) { return }

func (p *remotePage) RestoreDiscard(entries []engine.SessionEntry, current int, s engine.DiscardState, apply func(*engine.Doc)) {
}

func (p *remotePage) RestoreHistoryAt(entries []engine.SessionEntry, current int, scrollX, scrollY float64) {
}

func (p *remotePage) RevealFocusedEditable() {}

func (p *remotePage) SavePDFViewer() (r0 bool) { return }

func (p *remotePage) ScreenChanged() {}

func (p *remotePage) SelectInspectedElement(id string, target *engine.Page, generation uint64, ref string) {
}

func (p *remotePage) SelectSheetDone(id uint64, picked []int) {}

func (p *remotePage) SendTouch(ev platform.TouchEvent, panning bool) (r0 <-chan engine.TouchAck) {
	return
}

func (p *remotePage) SessionHistoryNow() (entries []engine.SessionEntry, current int) { return }

func (p *remotePage) SetAccessibility(m *a11y.Mirror) {}

func (p *remotePage) SetCaretBrowsing(on bool) {}

func (p *remotePage) SetDesktopSite(on bool) {}

func (p *remotePage) SetDisplayScale(scale float64) {}

func (p *remotePage) SetForcedDark(on bool) {}

func (p *remotePage) SetFullscreenState(on bool) {}

// SetPointerLockState: remote tabs refuse pointer lock until the tab
// protocol carries it (no OnPointerLock in the tab process).
func (p *remotePage) SetPointerLockState(on bool) {}

func (p *remotePage) SetMediaPrefs(m engine.MediaPrefs) {}

func (p *remotePage) SetPrefersDark(dark bool) {}

func (p *remotePage) SetSmoothScroll(on bool) {}

func (p *remotePage) ShowsPDFViewer() (r0 bool) { return }

func (p *remotePage) StopCapture() {}

func (p *remotePage) StopDisplayCapture() {}

func (p *remotePage) StopMediaCapture() {}

func (p *remotePage) StopOutOfMemory() {}

func (p *remotePage) StopScript() {}

func (p *remotePage) Tap(x, y int, mods platform.Mods) {}

func (p *remotePage) ToggleReader() {}

func (p *remotePage) TouchLongPress(x, y int, mods platform.Mods) (r0 <-chan engine.TouchPress) {
	return
}

func (p *remotePage) TouchPanImmediate() (r0 bool) { return }

func (p *remotePage) TouchScroll(x, y int, dx, dy float64) {}

func (p *remotePage) TouchSelectionClear(collapse bool) {}

func (p *remotePage) TouchSelectionCommand(cmd string) {}

func (p *remotePage) TouchSelectionMove(handle int, x, y int, begin bool) {}
