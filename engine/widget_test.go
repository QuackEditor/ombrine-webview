package engine

import (
	"net/url"
	"testing"

	"browser/internal/origin"
	"browser/profile"
	"browser/profile/widgets"
)

// Widget documents are secure contexts, but never get camera,
// microphone, location, clipboard reading, notifications, passkeys or
// WebRTC; frames nested in a widget neither.
func TestWidgetPowerfulFeaturesDenied(t *testing.T) {
	t.Parallel()
	child := newServer(t, map[string]string{"/": "<p>child"})
	srv := newServer(t, map[string]string{"/": `<iframe id=a allow="camera; microphone; geolocation; clipboard-read" src="` + child.URL + `/"></iframe>`})
	cp := newCapPage(t, true)
	cp.load(srv.URL + "/")
	cp.waitFor("frame", func(d *Doc) bool { return docAt(d, "a") != nil })
	u, _ := url.Parse("app://k3vqm7xdprtuwyzbcefghjn4a5/index.html")
	w := origin.FromURL(u)
	if w.IsOpaque() {
		t.Fatal("widget origin opaque")
	}
	cp.do(func(d *Doc) {
		top := d.ds
		if top.inWidget() {
			t.Fatal("website counted as a widget")
		}
		old := top.org
		top.org = w
		defer func() { top.org = old }()
		if !top.secureContextChain() {
			t.Error("widget is not a secure context")
		}
		for _, ds := range []*docState{top, docAt(d, "a")} {
			if !ds.inWidget() {
				t.Fatal("not in a widget")
			}
			for _, f := range []permFeature{featCamera, featMicrophone, featDisplayCapture, featLocation} {
				if _, ok := ds.captureGate(f); ok {
					t.Errorf("%v allowed", f)
				}
			}
			if ds.clipboardReadOrigin() != "" || ds.notificationOrigin() != "" {
				t.Error("clipboard read or notifications allowed")
			}
			if _, err := ds.pkCaller("", false, featPKGet, false); err == nil {
				t.Error("passkeys allowed")
			}
		}
		if h := (webHost{top.h}); h.RTCEnv() != nil || h.CaptureAvailable() {
			t.Error("WebRTC or capture available")
		}
	})
}

func TestWidgetNavigationPolicy(t *testing.T) {
	const a = "app://k3vqm7xdprtuwyzbcefghjn4a5"
	const b = "app://bbbbbbbbbbbbbbbbbbbbbbbbbb"
	p := func(s string) *url.URL { u, _ := url.Parse(s); return u }
	cases := []struct {
		init, target string
		top, nav     bool // nav: navigation (else subresource)
		ok           bool
	}{
		{a + "/index.html", a + "/game.js", false, false, true},
		{a + "/index.html", a + "/level2.html", true, true, true},
		{a + "/index.html", a + "/frame.html", false, true, true},
		{a + "/index.html", b + "/x.js", false, false, false},
		{a + "/index.html", b + "/", true, true, false},
		{"https://site.example/", a + "/", true, true, false},
		{"https://site.example/", a + "/x.png", false, false, false},
		{"about:apps", a + "/", true, true, true},
		{"about:newtab", a + "/", true, true, true},
		{"about:apps", a + "/", false, true, false},
		{"about:settings", a + "/", true, true, false},
		{"about:blank", a + "/", true, true, false},
		{"https://site.example/", "about:apps", true, true, false},
		{"about:settings", "about:apps", true, true, true},
	}
	for _, c := range cases {
		var err error
		if c.nav {
			err = navigationAllowed(p(c.init), p(c.target), c.top)
		} else {
			err = subresourceAllowed(p(c.init), p(c.target))
		}
		if (err == nil) != c.ok {
			t.Errorf("%s -> %s (top %v nav %v): %v, want ok=%v", c.init, c.target, c.top, c.nav, err, c.ok)
		}
	}
}

// A widget page loads and runs its own script through the profile's
// app: handler.
func TestWidgetPageLoads(t *testing.T) {
	t.Parallel()
	prof := profile.OpenInMemory()
	s, _ := prof.Widgets()
	w, err := s.Create("W", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(w.ID, widgets.Change{Write: map[string][]byte{
		"index.html": []byte(`<!doctype html><title>Widget</title><p id=p>hi</p><script src="app.js"></script>`),
		"app.js":     []byte(`console.log("widget script ran")`),
	}}); err != nil {
		t.Fatal(err)
	}
	tp := newTestPage(t, true, func(c *Config) { c.Profile = prof })
	if f := FixupURL(w.ID.Origin()); f != w.ID.Origin() { // "" would mean search terms
		t.Errorf("FixupURL(%q) = %q", w.ID.Origin(), f)
	}
	tp.load(w.ID.Origin() + "/")
	tp.waitFor("script", func(d *Doc) bool { return tp.logs.has("log widget script ran") })
	tp.do(func(d *Doc) {
		if !d.ds.inWidget() || d.ds.org.Serialize() != w.ID.Origin() {
			t.Errorf("origin %q", d.ds.org.Serialize())
		}
	})
}

func TestAppAccelerationDefaults(t *testing.T) {
	t.Setenv("BROWSER_GPU", "")
	t.Setenv("BROWSER_HWCODEC", "")
	prof := profile.OpenInMemory()
	s, _ := prof.Widgets()
	for _, kind := range []widgets.Kind{widgets.Online, widgets.Offline} {
		w, err := s.Create("Renderer", kind, nil, widgets.Made)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("<p>Test")}}); err != nil {
			t.Fatal(err)
		}
		tp := newTestPage(t, true, func(c *Config) { c.Profile = prof })
		tp.load(w.ID.Origin() + "/")
		check := func(gpu, video bool) {
			tp.do(func(d *Doc) {
				ds := d.ds
				if g, v := ds.gpuAllowed(), ds.hwVideoAllowed(); g != gpu || v != video {
					t.Errorf("%s (%s) got GPU %t video %t, want %t %t", kind, ds.jsSite, g, v, gpu, video)
				}
			})
		}
		check(kind == widgets.Offline, kind == widgets.Offline)
		if kind == widgets.Offline {
			tp.do(func(d *Doc) {
				if (webHost{&host{ds: d.ds}}).HardwareVideoEncodingAllowed() {
					t.Error("offline decoding granted encoding")
				}
			})
			for _, perm := range []profile.Toggle{profile.ToggleBlock, profile.ToggleDefault} {
				if err := SetGPUPermission(prof.PermissionPrefs(), w.ID.Origin(), perm); err != nil {
					t.Fatal(err)
				}
				if err := SetHWVideoPermission(prof.PermissionPrefs(), w.ID.Origin(), perm); err != nil {
					t.Fatal(err)
				}
				check(perm == profile.ToggleDefault, perm == profile.ToggleDefault)
			}
			t.Setenv("BROWSER_GPU", "0")
			check(false, true)
			t.Setenv("BROWSER_GPU", "")
			t.Setenv("BROWSER_HWCODEC", "off")
			check(true, false)
			t.Setenv("BROWSER_HWCODEC", "")
			if err := SetGPUMode(prof.Prefs(), GPUModeOff); err != nil {
				t.Fatal(err)
			}
			if err := SetHWVideoMode(prof.Prefs(), HWVideoOff); err != nil {
				t.Fatal(err)
			}
			check(false, false)
		}
	}
}
