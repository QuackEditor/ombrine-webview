package ui

// Camera, microphone and screen capture of a page in a tab process
// (tabproc/host/capture.go checks the tab's requests): the browser's own
// prompt, built from the system's devices and screens, and the profile's
// decisions, which only the browser stores.

import (
	"image"
	"sync"

	"browser/engine"
	"browser/platform"
	"browser/profile"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// systemCapture is the browser process's capture backend (package
// platform's: the system's, or a test's fake).
type systemCapture struct{}

func (systemCapture) Devices() ([]platform.DeviceInfo, error) { return platform.Devices() }
func (systemCapture) WatchDevices(fn func()) func()           { return platform.WatchDevices(fn) }
func (systemCapture) OpenCamera(id string, want platform.VideoFormat) (platform.VideoCapture, error) {
	return platform.OpenCamera(id, want)
}
func (systemCapture) OpenAudioInput(c platform.AudioCaptureConfig) (platform.AudioCapture, error) {
	return platform.OpenAudioInput(c)
}
func (systemCapture) ScreenCapture(w platform.Window) (platform.ScreenCapturer, error) {
	return platform.ScreenCapture(w)
}
func (systemCapture) RequestOSCapturePermission(k platform.DeviceKind) error {
	return platform.RequestOSCapturePermission(k)
}

// mediaDecision is the profile's decision of kind for origin; an
// embargo after dismissals reads as a block.
func (p *remotePage) mediaDecision(ps *profile.PrefStore, origin, kind string) uint8 {
	v := engine.MediaPermission(ps, origin, kind)
	if v == profile.ToggleDefault && engine.PermissionEmbargoed(ps, origin, kind) {
		v = profile.ToggleBlock
	}
	return decisionOf(v)
}

// captureDecision: host.Options.CaptureDecision.
func (p *remotePage) captureDecision(origin string) (uint8, uint8) {
	ps := p.prefs()
	if ps == nil || !secureOrigin(origin) {
		return proto.DecisionBlock, proto.DecisionBlock
	}
	return p.mediaDecision(ps, origin, engine.PermissionCamera), p.mediaDecision(ps, origin, engine.PermissionMicrophone)
}

// capturePrompt shows the browser's capture prompt
// (host.Options.OnCapturePrompt) and stores a remembered choice.
func (p *remotePage) capturePrompt(q host.CapturePrompt, cancel <-chan struct{}) host.CaptureChoice {
	ps := p.prefs()
	no := host.CaptureChoice{Dismissed: true}
	if ps == nil || p.cfg.OnPermissionRequest == nil || !secureOrigin(q.Origin) {
		return no
	}
	var kinds []string
	if q.Camera {
		kinds = append(kinds, engine.PermissionCamera)
	}
	if q.Microphone {
		kinds = append(kinds, engine.PermissionMicrophone)
	}
	for _, k := range kinds {
		if engine.PermissionEmbargoed(ps, q.Origin, k) || engine.MediaPermission(ps, q.Origin, k) == profile.ToggleBlock {
			return host.CaptureChoice{}
		}
	}
	req := engine.PermissionRequest{
		ID: remotePermIDBase + remotePermIDs.Add(1), Origin: q.Origin, TopOrigin: q.Origin, Cancel: cancel,
		Camera: q.Camera, Microphone: q.Microphone, Display: q.Display, DisplayAudio: q.DisplayAudio,
		NoMonitors:  q.Display && !q.MonitorAllowed,
		CanRemember: q.CanRemember && !p.cfg.Profile.Private(),
	}
	for _, d := range q.Cameras {
		req.Cameras = append(req.Cameras, engine.DeviceChoice{Token: d.ID, Label: d.Label, Default: d.Default})
	}
	for _, d := range q.Microphones {
		req.Microphones = append(req.Microphones, engine.DeviceChoice{Token: d.ID, Label: d.Label, Default: d.Default})
	}
	const tabToken = "this-tab"
	sources := map[string]platform.DisplaySource{}
	if q.Display {
		if q.SelfAllowed {
			req.Displays = append(req.Displays, engine.DisplayChoice{Token: tabToken, Kind: "browser", Title: p.title()})
		}
		sc, err := platform.ScreenCapture(nil)
		if err == nil && sc != nil {
			srcs, _ := sc.Sources()
			for _, s := range srcs {
				if !q.MonitorAllowed && s.Kind == platform.DisplayMonitor {
					continue
				}
				sources[s.ID] = s
				id := s.ID
				req.Displays = append(req.Displays, engine.DisplayChoice{Token: id, Kind: s.Kind.String(), Title: s.Title,
					Thumbnail: func(max image.Point) *image.RGBA {
						defer func() { _ = recover() }()
						m, err := sc.Thumbnail(id, max)
						if err != nil {
							return nil
						}
						return m
					}})
			}
			_, windows := sc.(platform.WindowPicker)
			req.SystemPicker = sc.SystemPicker() && (q.MonitorAllowed || windows) // a picker that cannot leave out screens is not offered
		}
		if len(req.Displays) == 0 && !req.SystemPicker {
			return host.CaptureChoice{} // nothing to share (as in one process: no prompt)
		}
	}
	answer := make(chan engine.PermissionDecision, 1)
	var once sync.Once
	p.cfg.OnPermissionRequest(req, func(d engine.PermissionDecision) {
		once.Do(func() { answer <- d })
	})
	var d engine.PermissionDecision
	select {
	case d = <-answer:
	case <-cancel:
		return no
	}
	if d.Dismissed {
		for _, k := range kinds {
			engine.RecordPermissionDismissal(ps, q.Origin, k)
		}
		return no
	}
	for _, k := range kinds {
		engine.ClearPermissionDismissals(ps, q.Origin, k)
		if d.Remember && req.CanRemember {
			v := profile.ToggleBlock
			if d.Allow {
				v = profile.ToggleAllow
			}
			engine.SetMediaPermission(ps, q.Origin, k, v)
		}
	}
	if !d.Allow {
		return host.CaptureChoice{}
	}
	// "" is the default device (engine.PermissionDecision).
	c := host.CaptureChoice{Allow: true, Remember: d.Remember && req.CanRemember,
		Camera: deviceOrDefault(d.Camera, q.Cameras), Microphone: deviceOrDefault(d.Microphone, q.Microphones)}
	if q.Display {
		switch d.DisplaySource {
		case tabToken:
			if !q.SelfAllowed {
				return host.CaptureChoice{}
			}
			c.DisplayTab = true
		case engine.SystemPickerToken:
			if !req.SystemPicker {
				return host.CaptureChoice{}
			}
			c.DisplayPicker, c.DisplayKind = true, platform.DisplayMonitor
			if !q.MonitorAllowed {
				c.DisplayKind = platform.DisplayWindow
			}
		default:
			s, ok := sources[d.DisplaySource]
			if !ok {
				return host.CaptureChoice{}
			}
			c.DisplayID, c.DisplayKind = s.ID, s.Kind
		}
		c.DisplayAudio = d.ShareAudio && q.DisplayAudio
	}
	return c
}

// deviceOrDefault is the handle chosen, or with none the default (else
// the first) device offered.
func deviceOrDefault(h string, l []platform.DeviceInfo) string {
	if h != "" || len(l) == 0 {
		return h
	}
	for _, d := range l {
		if d.Default {
			return d.ID
		}
	}
	return l[0].ID
}

// title is the page's title (the "this tab" choice).
func (p *remotePage) title() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st.Title
}

// onCaptureState: the devices the browser opened for the tab
// (host.Options.OnCaptureState), for the indicators.
func (p *remotePage) onCaptureState(l host.CaptureLive) {
	s := engine.CaptureState{Camera: l.Camera, Microphone: l.Microphone, Screen: l.Screen, Surface: l.Surface,
		CameraBlocked: l.CameraBlocked, MicrophoneBlocked: l.MicrophoneBlocked}
	if l.Camera || l.Microphone || l.Screen {
		s.Origin = l.Origin
	}
	if l.CameraBlocked || l.MicrophoneBlocked {
		s.BlockedOrigin = l.Origin
	}
	p.mu.Lock()
	p.capture = s
	p.mu.Unlock()
	if p.cfg.OnCaptureState != nil {
		p.cfg.OnCaptureState(s)
	}
}

func (p *remotePage) CaptureState() engine.CaptureState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.capture
}

// SetFullscreenState: the window's fullscreen state for the page.
func (p *remotePage) SetFullscreenState(on bool) {
	if t := p.current(); t != nil {
		t.SetFullscreenState(on)
	}
}

// PointerLockWanted, FullscreenWanted: a queued grant still stands
// (pointerlock.go queuedGrants); the current tab process's.
func (p *remotePage) PointerLockWanted(origin string) bool {
	t := p.current()
	return t != nil && t.PointerLockWanted(origin)
}

func (p *remotePage) FullscreenWanted(origin string) bool {
	t := p.current()
	return t != nil && t.FullscreenWanted(origin)
}

func (p *remotePage) WithdrawPendingGrants(lock, full bool) {
	if t := p.current(); t != nil {
		t.WithdrawPendingGrants(lock, full)
	}
}

// SetPointerLockState: the browser ended the page's pointer lock.
func (p *remotePage) SetPointerLockState(on bool) {
	if t := p.current(); t != nil {
		t.SetPointerLockState(on)
	}
}

func (p *remotePage) StopCapture() {
	if t := p.current(); t != nil {
		t.StopCapture(true, true)
	}
}

func (p *remotePage) StopDisplayCapture() {
	if t := p.current(); t != nil {
		t.StopCapture(false, true)
	}
}

// StopMediaCapture (the app went to the background) ends every
// capture, screens too, as engine.Page.StopMediaCapture.
func (p *remotePage) StopMediaCapture() {
	if t := p.current(); t != nil {
		t.StopCapture(true, true)
	}
}
