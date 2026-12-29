//go:build quack

package engine

import (
	"image"
	"sync/atomic"
	"time"

	"browser/dom"
	"browser/netload"
	"browser/platform"
	"browser/profile"
)

// Embedded pages never switch into a browser document viewer. Keep the
// normal page scale and let ordinary DOM input pass through unchanged.
type pagePDFZoom struct{}
type pdfViewer struct{ closed atomic.Bool }

func (p *Page) effectiveDPR() float64                                 { return p.pageDPR }
func (*Page) pdfSyncTop()                                             {}
func (*Page) pdfPinchZoom(float64, float64, float64) bool             { return false }
func isPDFEmbed(*dom.Node) bool                                       { return false }
func isPDFMIME(string) bool                                           { return false }
func (*docState) loadPDF(*netload.Response)                           {}
func (*pdfViewer) close()                                             {}
func (*pdfViewer) canvas(*dom.Node) (*image.RGBA, bool)               { return nil, false }
func (*pdfViewer) onKey(*dom.Node, platform.KeyEvent) bool            { return false }
func (*pdfViewer) onEnter(*dom.Node) bool                             { return false }
func (*pdfViewer) onClick(*dom.Node) bool                             { return false }
func (*pdfViewer) a11yStep(*dom.Node, bool) bool                      { return false }
func (*pdfViewer) a11ySetValue(*dom.Node, string) bool                { return false }
func (*pdfViewer) isMouseDragging() bool                              { return false }
func (*pdfViewer) startSidebarMouseDrag(*dom.Node, float64, int) bool { return false }
func (*pdfViewer) moveSidebarDrag(float64)                            {}
func (*pdfViewer) endSidebarDrag(bool) bool                           { return false }
func (*pdfViewer) resetSidebarWidth()                                 {}
func (*pdfViewer) startSidebarTouchDrag(*touchPt) bool                { return false }
func (*pdfViewer) moveSidebarTouchDrag(*touchPt)                      {}
func (*pdfViewer) endSidebarTouchDrag(*touchPt, bool)                 {}
func (*pdfViewer) zoomWheel(platform.WheelEvent, float64, float64)    {}

func (*pdfViewer) scrollToFragment(string) bool { return false }

type ReaderState struct{}
type docReader struct{ req *readerReq }
type pageReader struct{}
type readerReq struct{}

func bookType(*netload.Response) string              { return "" }
func IsBookPath(string) bool                         { return false }
func clearBookPositions(*profile.Profile, time.Time) {}
func (*docState) loadBook(*netload.Response)         {}
func (*docState) saveBook()                          {}
func (*docState) bookProgress()                      {}
func (*docState) bookStep(int)                       {}
func (*docState) bookClick(*dom.Node) bool           { return false }
func (*docState) readerClick(*dom.Node) bool         { return false }
func (*docState) readerProbe()                       {}
func (*Page) readerNotify()                          {}
func readerReqFor(*histEntry) *readerReq             { return nil }
func (*docState) loadReader(*netload.Response) bool  { return false }

// Refuse downloads, including links activated with the download attribute.
func (*docState) downloadsBlocked() bool                                    { return true }
func (*docState) linkDownload(*dom.Node, string, string, bool) bool         { return true }
func mustDownload(*netload.Response) bool                                   { return false }
func (*Page) navDownload(*pendingNav, *netload.Response, *netload.Stream)   {}
func (*docState) frameDownload(sandboxFlags, navRequest, *netload.Response) {}
