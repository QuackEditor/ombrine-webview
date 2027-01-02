package windows

// Portable parts of the OS media controls (mediacontrols_windows.go):
// the SystemMediaTransportControls interface ids, vtable slots and
// enumerations, and the mapping between the browser's media session
// and the controls' buttons. Sources: the Windows SDK IDL
// windows.media.idl and its windows.media.h (vtable order: the
// IInspectable methods 0-5, then the interface's members in IDL
// order, a property's get before its put).

import (
	"slices"
	"strings"

	"browser/platform/osmedia"
)

const smtcClass = "Windows.Media.SystemMediaTransportControls"

var (
	// ISystemMediaTransportControlsInterop (systemmediatransportcontrolsinterop.h).
	iidSMTCInterop = mkCapGUID(0xDDB0472D, 0xC911, 0x4A1F, 0x86, 0xD9, 0xDC, 0x3D, 0x71, 0xA9, 0x5F, 0x5A)
	// ISystemMediaTransportControls.
	iidSMTC = mkCapGUID(0x99FA3FF4, 0x1742, 0x42A6, 0x90, 0x2E, 0x08, 0x7D, 0x41, 0xF9, 0x65, 0xEC)
	// ISystemMediaTransportControlsDisplayUpdater.
	iidSMTCDisplayUpdater = mkCapGUID(0x8ABBC53E, 0xFA55, 0x4ECF, 0xAD, 0x8E, 0xC9, 0x84, 0xE5, 0xDD, 0x15, 0x50)
	// IMusicDisplayProperties.
	iidMusicDisplayProperties = mkCapGUID(0x6BBF0C59, 0xD0A0, 0x4D26, 0x92, 0xA0, 0xF9, 0x78, 0xE1, 0xD1, 0x8E, 0x7B)
	// TypedEventHandler<SystemMediaTransportControls,
	// SystemMediaTransportControlsButtonPressedEventArgs>.
	iidSMTCButtonHandler = mkCapGUID(0x0557E996, 0x7B23, 0x5BAE, 0xAA, 0x81, 0xEA, 0x0D, 0x67, 0x11, 0x43, 0xA4)
	iidCOMUnknown        = mkCapGUID(0x00000000, 0x0000, 0x0000, 0xC0, 0, 0, 0, 0, 0, 0, 0x46)
	iidCOMAgileObject    = mkCapGUID(0x94EA2B94, 0xE9CC, 0x49E0, 0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90)
	// The artwork (the display updater's Thumbnail): a
	// RandomAccessStreamReference over the browser's PNG
	// (windows.storage.streams.idl).
	iidRandomAccessStream  = mkCapGUID(0x905A0FE1, 0xBC53, 0x11DF, 0x8C, 0x49, 0x00, 0x1E, 0x4F, 0xC6, 0x86, 0xDA)
	iidRASReferenceStatics = mkCapGUID(0x857309DC, 0x3FBF, 0x4E7D, 0x98, 0x6F, 0xEF, 0x3B, 0x1A, 0x07, 0xA9, 0x64)
)

const rasReferenceClass = "Windows.Storage.Streams.RandomAccessStreamReference"

// Vtable slots.
const (
	vtSMTCInteropGetForWindow = 6

	vtSMTCPutPlaybackStatus = 7
	vtSMTCGetDisplayUpdater = 8
	vtSMTCPutIsEnabled      = 11
	vtSMTCPutIsPlayEnabled  = 13
	vtSMTCPutIsStopEnabled  = 15
	vtSMTCPutIsPauseEnabled = 17
	vtSMTCPutIsFFEnabled    = 21
	vtSMTCPutIsRewEnabled   = 23
	vtSMTCPutIsPrevEnabled  = 25
	vtSMTCPutIsNextEnabled  = 27
	vtSMTCAddButtonPressed  = 32
	vtSMTCRemButtonPressed  = 33

	vtUpdaterPutType           = 7
	vtUpdaterPutThumbnail      = 11
	vtUpdaterGetMusicProps     = 12
	vtUpdaterClearAll          = 16
	vtUpdaterUpdate            = 17
	vtMusicPutTitle            = 7
	vtMusicPutArtist           = 11
	vtButtonArgsGetButton      = 6
	vtRASRefCreateFromStream   = 8
	smtcMediaPlaybackTypeMusic = 1
)

// MediaPlaybackStatus.
const (
	smtcStatusClosed  = 0
	smtcStatusStopped = 2
	smtcStatusPlaying = 3
	smtcStatusPaused  = 4
)

// smtcButtons are SystemMediaTransportControlsButton's values and the
// actions they run (Record and the channel buttons have none).
var smtcButtons = map[int32]string{0: "play", 1: "pause", 2: "stop", 4: "seekforward", 5: "seekbackward", 6: "nexttrack", 7: "previoustrack"}

// smtcEnabled is which buttons the controls offer for s, by the
// put_Is*Enabled slot.
func smtcEnabled(s osmedia.Session) map[int]bool {
	has := func(a string) bool { return slices.Contains(s.Actions, a) }
	return map[int]bool{
		vtSMTCPutIsPlayEnabled:  has("play"),
		vtSMTCPutIsPauseEnabled: has("pause"),
		vtSMTCPutIsStopEnabled:  has("stop"),
		vtSMTCPutIsFFEnabled:    has("seekforward"),
		vtSMTCPutIsRewEnabled:   has("seekbackward"),
		vtSMTCPutIsNextEnabled:  has("nexttrack"),
		vtSMTCPutIsPrevEnabled:  has("previoustrack"),
	}
}

// smtcStatus is the MediaPlaybackStatus for s.
func smtcStatus(s osmedia.Session) int {
	switch s.State {
	case "playing":
		return smtcStatusPlaying
	case "paused":
		return smtcStatusPaused
	}
	return smtcStatusClosed
}

// smtcAction is the action for a pressed button, "" when the session
// does not offer it. A Stop key pauses when the page has no stop.
func smtcAction(button int32, s osmedia.Session) string {
	a, ok := smtcButtons[button]
	if !ok {
		return ""
	}
	if a == "stop" && !slices.Contains(s.Actions, "stop") {
		a = "pause"
	}
	if !slices.Contains(s.Actions, a) {
		return ""
	}
	return a
}

// smtcText makes s fit an HSTRING: no NULs, at most 1024 UTF-16 units
// worth of bytes.
func smtcText(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "\uFFFD")
	if len(s) > 1024 {
		s = strings.ToValidUTF8(s[:1024], "")
	}
	return s
}
