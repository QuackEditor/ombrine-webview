//go:build ios

package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"

	"browser/engine"
	"browser/internal/appcatalog"
	"browser/internal/gctune"
	"browser/internal/iosenv"
	"browser/netload"
	"browser/platform/android"
	"browser/platform/mediahelper"
	"browser/profile"
	"browser/rtc/pc"
	"browser/ui"
)

var iosStarted atomic.Bool

// startIOS validates the Swift shell's startup parameters, configures
// the iOS runtime environment and memory limits, launches the browser
// in a background goroutine, and returns 0 immediately.
//
// Return codes:
//
//	 0  started (Go takes ownership of fd)
//	-1  invalid socket fd (not an open AF_UNIX stream socket; caller retains fd)
//	-2  already started (caller retains fd)
//	-3  internal panic recovered at cgo boundary (caller retains fd)
func startIOS(fd int, dataDir, cacheDir, lang string, memLimitBytes int64, scale float64) int32 {
	if fd < 0 {
		return -1
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || uint32(st.Mode)&syscall.S_IFMT != syscall.S_IFSOCK {
		return -1
	}
	typ, err := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_TYPE)
	if err != nil || typ != syscall.SOCK_STREAM {
		return -1
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		return -1
	}
	if _, ok := sa.(*syscall.SockaddrUnix); !ok {
		return -1
	}
	if !iosStarted.CompareAndSwap(false, true) {
		return -2
	}
	iosenv.Configure(dataDir, cacheDir, lang, memLimitBytes, scale)
	iosenv.SetStartFD(fd)
	engine.SetIOSHardwareVideo(mediahelper.IOSVideoInstalled())
	gctune.Start(gctune.Config{})
	engine.ScaleProcessBudgets(gctune.PhysicalMemory())
	engine.ApplyMobileBudgets(gctune.BudgetScale())
	go runIOSBrowser()
	return 0
}

// iosMemoryWarning responds to UIApplication didReceiveMemoryWarning:
// drops shared caches immediately and delivers a critical pressure event
// to the active window so background tabs are discarded and memory is
// returned to the OS.
func iosMemoryWarning() {
	engine.TrimSharedCaches()
	android.NotifyMemoryWarning()
}

// iosSetMemLimit updates GOMEMLIMIT, process-wide DOM/JS/MSE ceilings,
// and mobile cache budgets when os_proc_available_memory changes.
func iosSetMemLimit(memLimitBytes int64) {
	if memLimitBytes <= 0 {
		return
	}
	gctune.SetMemLimit(memLimitBytes)
	engine.ScaleProcessBudgets(gctune.PhysicalMemory())
	engine.ApplyMobileBudgets(gctune.BudgetScale())
}

// runIOSBrowser runs the browser UI inside the iOS app process without
// parsing CLI flags or calling os.Exit.
func runIOSBrowser() {
	engine.SetRTCNet(secureRTCNet(pc.SystemNet()))
	if langs := iosenv.Locales(); len(langs) > 0 {
		netload.SetSystemLanguages(netload.ExpandLanguages(langs))
	} else {
		netload.SetSystemLanguages([]string{"en-US", "en"})
	}
	profDir, _ := profile.DefaultDir()
	cacheDir, _ := profile.DefaultCacheDir()
	var prof *profile.Profile
	if profDir != "" {
		if p, err := profile.Open(profile.Options{
			Dir:      profDir,
			CacheDir: cacheDir,
			LockWait: retryLockWait,
		}); err == nil {
			prof = p
		} else {
			warn("ios: cannot open profile:", err, "- using temporary private profile")
		}
	}
	if prof == nil {
		prof = profile.OpenPrivate(profile.ReadPrefs(profDir))
	}
	applyEmojiStyle(prof)
	netload.SetDefaultNetworkState(prof.NetworkState())
	iosenv.OnNetworkChange(func() {
		prof.NetworkState().CloseConnections()
	})
	applyPersonPosture(prof, profDir, prof.Private(), false)
	initUILanguage(prof, true)

	var catalog *appcatalog.Source
	home := ""
	if bundle := iosenv.BundleDir(); bundle != "" && !prof.Private() {
		path := filepath.Join(bundle, "Catalog", "trust.json")
		if _, err := os.Stat(path); err == nil {
			catalog, err = appcatalog.OpenBundle(path, prof.Dir())
			if err != nil {
				warn("ios: bundled catalogue:", err)
			} else {
				home = "about:apps?view=discover"
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			warn("ios: catalogue path:", err)
		}
	}
	if catalog == nil && !prof.Private() {
		var err error
		if catalog, err = appcatalog.OpenOfficial(prof.Dir()); err != nil {
			catalog = nil
			warn("ios: official catalogue:", err)
		}
	}
	cfg := ui.Config{
		AppCatalog:      catalog,
		Home:            home,
		Width:           390,
		Height:          844,
		Scripting:       true,
		Profile:         prof,
		Private:         prof.Private(),
		FirstRun:        iosFirstRun(prof.Private(), catalog),
		RestoreGeometry: false,
	}
	if err := ui.Run(cfg); err != nil {
		warn("ios: ui exited:", err)
	}
	if err := prof.Close(); err != nil {
		warn("ios: saving profile:", err)
	}
}
