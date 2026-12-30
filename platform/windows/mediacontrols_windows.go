package windows

// OS media controls on Windows: the window's
// SystemMediaTransportControls (the media overlay of the volume keys
// and the quick settings, media keys, Bluetooth headsets). All WinRT
// calls run on one goroutine locked to an MTA thread; the button
// handler is a COM delegate in the process heap that calls the window's
// handler (portable parts in mediacontrols.go).

import (
	"bytes"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"browser/platform/osmedia"
)

var _ osmedia.Controls = (*Window)(nil)

// winMedia is a window's media controls state.
type winMedia struct {
	mu      sync.Mutex
	sess    osmedia.Session
	handler func(action string, seekTime float64)
	started bool
	closed  bool
	err     string // the first failure (tests)
	wake    chan struct{}
	done    chan struct{}
	exited  chan struct{}
}

// SetMediaActionHandler implements osmedia.Controls.
func (w *Window) SetMediaActionHandler(fn func(action string, seekTime float64)) {
	m := &w.media
	m.mu.Lock()
	m.handler = fn
	m.mu.Unlock()
}

// SetMediaSession implements osmedia.Controls.
func (w *Window) SetMediaSession(s osmedia.Session) {
	m := &w.media
	s.Title, s.Artist = smtcText(s.Title), smtcText(s.Artist)
	if smtcStatus(s) == smtcStatusClosed {
		s.State = "none" // unknown states show nothing
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.sess = s
	if !m.started {
		if s.State == "none" {
			m.mu.Unlock()
			return // nothing to show yet
		}
		m.started = true
		m.wake, m.done, m.exited = make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
		go w.mediaLoop()
	}
	m.mu.Unlock()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// closeMedia stops the controls (Window.Close).
func (w *Window) closeMedia() {
	m := &w.media
	m.mu.Lock()
	started := m.started && !m.closed
	m.closed = true
	m.mu.Unlock()
	if started {
		close(m.done)
		<-m.exited
	}
}

func (w *Window) mediaLoop() {
	m := &w.media
	defer close(m.exited)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); !failed(hr) {
		defer procCoUninitialize.Call()
	}
	var ctl, updater, handler uintptr
	var token int64
	var thumb smtcThumb // the artwork the updater has
	defer func() {
		if ctl != 0 {
			if token != 0 {
				comCall(ctl, vtSMTCRemButtonPressed, i64args(nil, token)...) // EventRegistrationToken by value
			}
			comCall(ctl, vtSMTCPutIsEnabled, 0)
		}
		comRelease(&updater)
		comRelease(&ctl)
		comRelease(&handler)
	}()
	fail := func(op string, hr uintptr) {
		m.mu.Lock()
		if m.err == "" {
			m.err = wgcErr(op, hr).Error()
		}
		m.mu.Unlock()
	}
	for _, p := range []*syscall.LazyProc{wgcProcRoGetActivationFactory, wgcProcWindowsCreateString, wgcProcWindowsDeleteString} {
		if p.Find() != nil { // no WinRT: Call would panic
			m.mu.Lock()
			m.err = "smtc: WinRT unavailable"
			m.mu.Unlock()
			return
		}
	}
	f, err := wgcFactory(smtcClass, &iidSMTCInterop)
	if err != nil {
		m.mu.Lock()
		m.err = err.Error()
		m.mu.Unlock()
		return
	}
	hr := comCall(f, vtSMTCInteropGetForWindow, w.hwnd, uintptr(unsafe.Pointer(&iidSMTC)), uintptr(unsafe.Pointer(&ctl)))
	comRelease(&f)
	if failed(hr) || ctl == 0 {
		ctl = 0
		fail("GetForWindow", hr)
		return
	}
	if hr := comCall(ctl, vtSMTCGetDisplayUpdater, uintptr(unsafe.Pointer(&updater))); failed(hr) {
		updater = 0
	}
	handler = newSMTCDelegate(func(button int32) {
		m.mu.Lock()
		s, fn, closed := m.sess, m.handler, m.closed
		m.mu.Unlock()
		if a := smtcAction(button, s); a != "" && fn != nil && !closed { // a press in flight at Close is dropped
			fn(a, nanSeek)
		}
	})
	if handler != 0 {
		if hr := comCall(ctl, vtSMTCAddButtonPressed, handler, uintptr(unsafe.Pointer(&token))); failed(hr) {
			token = 0
			fail("add_ButtonPressed", hr)
		}
	}
	for {
		select {
		case <-m.done:
			return
		case <-m.wake:
		}
		m.mu.Lock()
		s := m.sess
		m.mu.Unlock()
		if op, hr := smtcPublish(ctl, updater, s, &thumb); op != "" {
			fail(op, hr)
		}
	}
}

// nanSeek is the seek time of actions without one (NaN).
var nanSeek = func() float64 { var z float64; return z / z }()

// smtcThumb is the artwork last given to the display updater.
type smtcThumb struct {
	set bool
	png []byte
}

var (
	shlwapi                                = syscall.NewLazyDLL("shlwapi.dll")
	procSHCreateMemStream                  = shlwapi.NewProc("SHCreateMemStream")
	procCreateRandomAccessStreamOverStream = shcore.NewProc("CreateRandomAccessStreamOverStream")
)

// smtcThumbnail makes a RandomAccessStreamReference over a copy of png
// (the browser's PNG; the caller releases it), or returns the call
// that failed.
func smtcThumbnail(png []byte) (ref uintptr, op string, res uintptr) {
	if len(png) == 0 || procSHCreateMemStream.Find() != nil || procCreateRandomAccessStreamOverStream.Find() != nil {
		return 0, "thumbnail streams unavailable", 0
	}
	ist, _, _ := procSHCreateMemStream.Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png))) // copies png
	if ist == 0 {
		return 0, "SHCreateMemStream", 0
	}
	defer comRelease(&ist)
	var ras uintptr
	if hr, _, _ := procCreateRandomAccessStreamOverStream.Call(ist, 0, uintptr(unsafe.Pointer(&iidRandomAccessStream)), uintptr(unsafe.Pointer(&ras))); failed(hr) || ras == 0 {
		return 0, "CreateRandomAccessStreamOverStream", hr
	}
	defer comRelease(&ras)
	f, err := wgcFactory(rasReferenceClass, &iidRASReferenceStatics)
	if err != nil {
		return 0, "RandomAccessStreamReference", 0
	}
	defer comRelease(&f)
	if hr := comCall(f, vtRASRefCreateFromStream, ras, uintptr(unsafe.Pointer(&ref))); failed(hr) {
		return 0, "CreateFromStream", hr
	}
	return ref, "", 0
}

// smtcPublish shows s; it returns the first call that failed ("" if
// none) and its HRESULT. thumb is the artwork the updater has.
func smtcPublish(ctl, updater uintptr, s osmedia.Session, thumb *smtcThumb) (op string, res uintptr) {
	// call is for value arguments only (no pointers: see music below).
	call := func(name string, obj uintptr, slot int, args ...uintptr) {
		if hr := comCall(obj, slot, args...); failed(hr) && op == "" {
			op, res = name, hr
		}
	}
	if s.State == "none" {
		call("put_PlaybackStatus", ctl, vtSMTCPutPlaybackStatus, smtcStatusClosed)
		if updater != 0 {
			call("ClearAll", updater, vtUpdaterClearAll)
			call("Update", updater, vtUpdaterUpdate)
			*thumb = smtcThumb{}
		}
		call("put_IsEnabled", ctl, vtSMTCPutIsEnabled, 0)
		return
	}
	call("put_IsEnabled", ctl, vtSMTCPutIsEnabled, 1)
	for slot, on := range smtcEnabled(s) {
		v := uintptr(0)
		if on {
			v = 1
		}
		call("put_Is*Enabled", ctl, slot, v)
	}
	call("put_PlaybackStatus", ctl, vtSMTCPutPlaybackStatus, uintptr(smtcStatus(s)))
	if updater == 0 {
		return
	}
	call("put_Type", updater, vtUpdaterPutType, smtcMediaPlaybackTypeMusic)
	var music uintptr
	// A direct comCall (//go:uintptrescapes keeps &music valid), never
	// through call: its variadic args would not.
	if hr := comCall(updater, vtUpdaterGetMusicProps, uintptr(unsafe.Pointer(&music))); failed(hr) && op == "" {
		op, res = "get_MusicProperties", hr
	}
	if music != 0 {
		if hr := putHString(music, vtMusicPutTitle, s.Title); failed(hr) && op == "" {
			op, res = "put_Title", hr
		}
		if hr := putHString(music, vtMusicPutArtist, s.Artist); failed(hr) && op == "" {
			op, res = "put_Artist", hr
		}
		comRelease(&music)
	}
	if !thumb.set || !bytes.Equal(thumb.png, s.Artwork) {
		var ref uintptr // none: a null reference clears it
		if len(s.Artwork) > 0 {
			var o string
			var h uintptr
			if ref, o, h = smtcThumbnail(s.Artwork); o != "" && op == "" {
				op, res = o, h
			}
		}
		call("put_Thumbnail", updater, vtUpdaterPutThumbnail, ref)
		comRelease(&ref)
		*thumb = smtcThumb{set: true, png: s.Artwork}
	}
	call("Update", updater, vtUpdaterUpdate)
	return
}

// putHString calls a property setter that takes an HSTRING.
func putHString(obj uintptr, slot int, s string) uintptr {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0
	}
	var hs uintptr
	if len(u) > 1 {
		if hr, _, _ := wgcProcWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&hs))); failed(hr) {
			return hr
		}
		defer wgcProcWindowsDeleteString.Call(hs)
	}
	return comCall(obj, slot, hs) // a null HSTRING is the empty string
}

// The ButtonPressed delegate: a COM object in the process heap whose
// Invoke reads the pressed button and calls a Go function (looked up by
// id, so no Go pointer is handed to Windows).

type smtcDelegate struct {
	vtbl uintptr
	ref  int32
	_    int32
	id   uintptr
}

var (
	smtcVtbl [4]uintptr
	smtcOnce sync.Once
	smtcMu   sync.Mutex
	smtcFns  = map[uintptr]func(int32){}
	smtcNext uintptr
)

func initSMTCDelegates() {
	smtcVtbl[vtQueryInterface] = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
		if ppv == 0 {
			return hrNoInterface
		}
		want := *(*capGUID)(ptrFromUintptr(riid))
		if want != iidCOMUnknown && want != iidCOMAgileObject && want != iidSMTCButtonHandler {
			*(*uintptr)(ptrFromUintptr(ppv)) = 0
			return hrNoInterface
		}
		d := (*smtcDelegate)(ptrFromUintptr(this))
		atomic.AddInt32(&d.ref, 1)
		*(*uintptr)(ptrFromUintptr(ppv)) = this
		return hrOK
	})
	smtcVtbl[vtAddRef] = syscall.NewCallback(func(this uintptr) uintptr {
		d := (*smtcDelegate)(ptrFromUintptr(this))
		return uintptr(atomic.AddInt32(&d.ref, 1))
	})
	smtcVtbl[vtRelease] = syscall.NewCallback(func(this uintptr) uintptr {
		d := (*smtcDelegate)(ptrFromUintptr(this))
		n := atomic.AddInt32(&d.ref, -1)
		if n == 0 {
			smtcMu.Lock()
			delete(smtcFns, d.id)
			smtcMu.Unlock()
			heap, _, _ := procGetProcessHeap.Call()
			procHeapFree.Call(heap, 0, this)
		}
		return uintptr(max(n, 0))
	})
	smtcVtbl[3] = syscall.NewCallback(func(this, sender, args uintptr) uintptr {
		d := (*smtcDelegate)(ptrFromUintptr(this))
		smtcMu.Lock()
		fn := smtcFns[d.id]
		smtcMu.Unlock()
		if fn == nil || args == 0 {
			return hrOK
		}
		var button int32
		if hr := comCall(args, vtButtonArgsGetButton, uintptr(unsafe.Pointer(&button))); failed(hr) {
			return hrOK
		}
		func() {
			defer func() { _ = recover() }()
			fn(button)
		}()
		return hrOK
	})
}

// newSMTCDelegate allocates a delegate with one reference (0 on
// failure).
func newSMTCDelegate(fn func(int32)) uintptr {
	smtcOnce.Do(initSMTCDelegates)
	heap, _, _ := procGetProcessHeap.Call()
	p, _, _ := procHeapAlloc.Call(heap, heapZeroMemory, unsafe.Sizeof(smtcDelegate{}))
	if p == 0 {
		return 0
	}
	smtcMu.Lock()
	smtcNext++
	id := smtcNext
	smtcFns[id] = fn
	smtcMu.Unlock()
	d := (*smtcDelegate)(ptrFromUintptr(p))
	d.vtbl = uintptr(unsafe.Pointer(&smtcVtbl[0]))
	d.ref = 1
	d.id = id
	return p
}
