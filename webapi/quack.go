//go:build quack

package webapi

import (
	"browser/canvas"
	"browser/dom"
	"browser/js"
	"image"
)

// Embedded documents keep the DOM, canvas and structured clone paths.
// The optional media hooks have no players, devices or transferable frames.
type mediaState struct{}
type mediaSessionState struct{}
type videoFrameHost struct{}
type mediaSource struct{}

func (*Window) installWebAudio()                                {}
func (*Window) installMediaCapture()                            {}
func (*Window) installMedia()                                   {}
func (*Window) installMediaRecorder()                           {}
func (*Window) installMediaCapabilities(*Class)                 {}
func (*Window) installWebCodecs()                               {}
func (*Window) installRTC()                                     {}
func (*Window) installRTCWorker()                               {}
func (*Window) mediaClose()                                     {}
func (*Window) rtcClose()                                       {}
func (*Window) mediaFreeze(bool)                                {}
func (*Window) mediaVisibility(bool)                            {}
func (*Window) rtcBlocksBFCache() bool                          { return false }
func (*Window) hasActiveAudioWorklets() bool                    { return false }
func (*Window) ThrottleOptOut() bool                            { return false }
func (*Window) videoImageSource(*dom.Node) imgSrc               { return imgSrc{} }
func (*Window) videoFrameSource(*Call, *videoFrameHost) imgSrc  { return imgSrc{} }
func (*Window) wcTransferable(*js.Object) (func(), bool, error) { return nil, false, nil }
func (*Window) DiscardMedia(*dom.Node) (string, float64)        { return "", 0 }
func (*Window) RestoreDiscardMedia(*dom.Node, string, float64)  {}
func (*Window) mediaNodesRemoved([]*dom.Node)                   {}
func (*Window) mediaNodesInserted(*dom.Node)                    {}
func (*Window) mediaSrcChanged(*dom.Node)                       {}
func (*Window) resumeLazyMedia(*dom.Node)                       {}
func (*Window) checkLazyMedia()                                 {}
func isMediaNode(*dom.Node) bool                                { return false }
func revokeMediaSourceURL(string)                               {}
func revokeMediaSourceURLFor(string, blobClient) bool           { return false }
func (*Window) registerMediaSourceURL(*mediaSource) string      { return "" }
func (*Window) noPlatformVideo() bool                           { return true }
func (*Window) noPlatformVideoEncoding() bool                   { return true }

type CaptureAvailability interface{ CaptureAvailable() bool }

func (*Window) captureHost() (interface{ PermissionState(string) string }, bool) { return nil, false }

const embeddedBuild = true

type glPageState struct{}
type glHost struct{}

func (*Window) installWebGL() {}
func (*Window) webglClose()   {}
func (*Window) installWasm()  {}

// No GL context can be created, including on an OffscreenCanvas.
func isWebGLID(string) (int, bool)                               { return 0, false }
func (*Window) getGLContext(*Call, *surface, int) js.Value       { return js.Null }
func (*Window) flushWebGLGPU()                                   {}
func (*Window) webglGPUAllowed() bool                            { return false }
func (*Window) WebGLSoftwareLive() bool                          { return false }
func (*Window) WebGLGPUStatus() (int, int)                       { return 0, 0 }
func (*Window) WebGLMemory() (int64, int)                        { return 0, 0 }
func (*Window) glBitmap(*surface) *image.RGBA                    { return nil }
func (*Window) glSnapshot(*surface) *image.RGBA                  { return nil }
func (*Window) glReadContext(*surface) *canvas.Context2D         { return nil }
func (*Window) glEncodeStraight(*surface, string) ([]byte, bool) { return nil, false }
func (*Window) glTransfer(*Call, *surface) js.Value              { return js.Null }
func (*glHost) resize(int, int)                                  {}
func (*glHost) Present() *image.RGBA                             { return nil }

type wasmState struct{}

func (*Window) CanvasOpaque(*dom.Node) (bool, int, int) { return false, 0, 0 }
func (*Window) closeWasm()                              {}
func (*Window) wasmMemory() int64                       { return 0 }
