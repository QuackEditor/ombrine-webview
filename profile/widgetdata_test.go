package profile

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"browser/internal/widgetid"
	"browser/profile/widgets"
)

func makeWidget(t *testing.T, p *Profile, kind widgets.Kind) string {
	t.Helper()
	s, err := p.Widgets()
	if err != nil {
		t.Fatal(err)
	}
	var servers []string
	if kind == widgets.Online {
		servers = []string{"https://api.example"}
	}
	w, err := s.Create("W", kind, servers, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	return w.ID.Origin()
}

// An offline widget's storage is capped at WidgetDataQuota and never
// evicted; an online widget (or an unknown app:// origin) gets no
// IndexedDB storage at all.
func TestWidgetBucketQuotas(t *testing.T) {
	p := OpenInMemory()
	p.sm.limitsHook = func(int64) (int64, int64) { return 1 << 30, 4 << 30 }
	off := makeWidget(t, p, widgets.Offline)
	on := makeWidget(t, p, widgets.Online)

	bo := p.StorageBucket(StorageKey{off, off})
	if _, q := bo.Estimate(); q != WidgetDataQuota {
		t.Fatalf("offline widget quota %d", q)
	}
	if !bo.protected() {
		t.Fatal("offline widget bucket can be evicted")
	}
	if _, _, err := idbPut(t, bo.IndexedDB(), "db", make([]byte, 64<<10), false); err != nil {
		t.Fatalf("offline widget write: %v", err)
	}
	for _, origin := range []string{on, "app://" + strings.Repeat("a", 26)} {
		b := p.StorageBucket(StorageKey{origin, origin})
		if _, q := b.Estimate(); q != 1 {
			t.Errorf("%s quota %d", origin, q)
		}
		if _, _, err := idbPut(t, b.IndexedDB(), "db", []byte("x"), false); err == nil {
			t.Errorf("%s stored IndexedDB data", origin)
		}
	}
	// websites are unaffected
	web := p.StorageBucket(StorageKey{"https://a.com", "https://a.com"})
	if _, q := web.Estimate(); q != 1<<30 || web.protected() {
		t.Fatalf("website quota %d", q)
	}
}

// An online widget keeps only settings in localStorage.
func TestWidgetLocalStorageCap(t *testing.T) {
	p := OpenInMemory()
	off := makeWidget(t, p, widgets.Offline)
	on := makeWidget(t, p, widgets.Online)
	big := strings.Repeat("x", WidgetSettingsUnits)
	if err := p.LocalStorage(off).Set("k", big); err != nil {
		t.Fatalf("offline widget: %v", err)
	}
	s := p.LocalStorage(on)
	if err := s.Set("city", "Brest"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("k", big); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("online widget stored %d units: %v", WidgetSettingsUnits, err)
	}
	if v, _ := s.Get("city"); v != "Brest" {
		t.Fatal("settings lost")
	}
	if err := p.LocalStorage("https://a.com").Set("k", big); err != nil {
		t.Fatalf("website: %v", err)
	}
}

// Clear browsing data keeps widget data, closed buckets included;
// ClearWidgetData removes it.
func TestWidgetDataSurvivesClearing(t *testing.T) {
	dir := t.TempDir()
	p, err := Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	off := makeWidget(t, p, widgets.Offline)
	if err := p.LocalStorage(off).Set("save", "level 3"); err != nil {
		t.Fatal(err)
	}
	if err := p.LocalStorage("https://a.com").Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	b := p.StorageBucket(StorageKey{off, off})
	if _, _, err := idbPut(t, b.IndexedDB(), "db", []byte("saves"), false); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	// reopened: the widget's bucket is on disk but not open
	p, err = Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if s, _ := p.Widgets(); len(s.List()) != 1 {
		t.Fatal("widget list not kept")
	}
	p.ClearAllSiteData()
	if v, _ := p.LocalStorage(off).Get("save"); v != "level 3" {
		t.Fatal("Clear browsing data removed a widget's localStorage")
	}
	if _, ok := p.LocalStorage("https://a.com").Get("k"); ok {
		t.Fatal("website data kept")
	}
	if v := idbGet(t, p.StorageBucket(StorageKey{off, off}).IndexedDB(), "db"); string(v) != "saves" {
		t.Fatalf("Clear browsing data removed a widget's IndexedDB: %q", v)
	}

	p.ClearWidgetData()
	if _, ok := p.LocalStorage(off).Get("save"); ok {
		t.Fatal("ClearWidgetData kept localStorage")
	}
	if v := idbGet(t, p.StorageBucket(StorageKey{off, off}).IndexedDB(), "db"); v != nil {
		t.Fatal("ClearWidgetData kept IndexedDB")
	}
	if s, _ := p.Widgets(); len(s.List()) != 1 {
		t.Fatal("ClearWidgetData removed the widget's files")
	}
}

// Review fixes: website pressure never evicts widget data (IndexedDB
// buckets and localStorage, loaded or not); private profiles and
// detached buckets keep the widget caps; an area opened before the
// widget was installed gets the right cap; ClearSite clears a widget.
func TestWidgetDataNotEvicted(t *testing.T) {
	p := OpenInMemory()
	off := makeWidget(t, p, widgets.Offline)
	bo := p.StorageBucket(StorageKey{off, off})
	if _, _, err := idbPut(t, bo.IndexedDB(), "db", make([]byte, 32<<10), false); err != nil {
		t.Fatal(err)
	}
	web := p.StorageBucket(StorageKey{"https://a.com", "https://a.com"})
	if _, _, err := idbPut(t, web.IndexedDB(), "db", make([]byte, 32<<10), false); err != nil {
		t.Fatal(err)
	}
	p.sm.limitsHook = func(int64) (int64, int64) { return 1 << 30, 1 } // everything is over
	evicted := p.sm.evictPass()
	for _, k := range evicted {
		if isWidgetOrigin(k.Origin) {
			t.Fatal("widget bucket evicted")
		}
	}
	if len(evicted) != 1 {
		t.Errorf("evicted %v, want the website", evicted)
	}
	if v := idbGet(t, bo.IndexedDB(), "db"); len(v) != 32<<10 {
		t.Fatal("widget data lost")
	}

	// localStorage: a website filling the profile cap can't evict the
	// widget's area
	q := OpenInMemory()
	offQ := makeWidget(t, q, widgets.Offline)
	q.storage.limit = 64 << 10
	if err := q.LocalStorage(offQ).Set("save", strings.Repeat("s", 20<<10)); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 30<<10)
	q.LocalStorage("https://b.com").Set("k", big)
	if err := q.LocalStorage("https://c.com").Set("k", big); err != nil { // needs eviction: b.com goes, never the widget
		t.Fatal(err)
	}
	if v, _ := q.LocalStorage(offQ).Get("save"); len(v) != 20<<10 {
		t.Fatal("website evicted widget localStorage")
	}
}

func TestWidgetCapsEverywhere(t *testing.T) {
	p := OpenInMemory() // no limitsHook: the private-profile path
	on := makeWidget(t, p, widgets.Online)
	off := makeWidget(t, p, widgets.Offline)
	if _, q := p.StorageBucket(StorageKey{on, on}).Estimate(); q != 1 {
		t.Errorf("online widget estimate %d", q)
	}
	if _, q := p.StorageBucket(StorageKey{off, off}).Estimate(); q != WidgetDataQuota {
		t.Errorf("offline widget estimate %d", q)
	}
	d := &Bucket{key: StorageKey{on, on}, m: p.sm, detached: true}
	if q := d.partQuota(partIDB); q != 1 {
		t.Errorf("detached online widget quota %d", q)
	}

	// an area opened before the widget existed
	libID, _ := widgetid.FromShortName("pocket-garden")
	lib := libID.Origin()
	_ = p.LocalStorage(lib) // loaded with the settings cap: not installed yet
	s, _ := p.Widgets()
	if _, err := s.InstallLibrary("pocket-garden", "Pocket garden", widgets.Offline, nil); err != nil {
		t.Fatal(err)
	}
	if err := p.LocalStorage(lib).Set("k", strings.Repeat("x", WidgetSettingsUnits)); err != nil {
		t.Fatalf("installed offline widget kept the settings cap: %v", err)
	}

	// ClearSite on a widget's key clears its storage
	if err := p.LocalStorage(off).Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if NormalizeSite(off) != off {
		t.Fatalf("NormalizeSite(%q) = %q", off, NormalizeSite(off))
	}
	p.ClearSite(off)
	if _, ok := p.LocalStorage(off).Get("k"); ok {
		t.Fatal("ClearSite kept widget data")
	}
}

// DeleteWidget removes the widget's data too: a library widget installed
// again starts empty. Closing the profile never opens the store, and
// Widgets after Close fails instead of returning nothing.
func TestDeleteWidgetClearsData(t *testing.T) {
	p := OpenInMemory()
	s, _ := p.Widgets()
	w, err := s.InstallLibrary("pocket-garden", "Garden", widgets.Offline, nil)
	if err != nil {
		t.Fatal(err)
	}
	o := w.ID.Origin()
	if err := p.LocalStorage(o).Set("save", "x"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := idbPut(t, p.StorageBucket(StorageKey{o, o}).IndexedDB(), "db", []byte("saves"), false); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteWidget(w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InstallLibrary("pocket-garden", "Garden", widgets.Offline, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.LocalStorage(o).Get("save"); ok {
		t.Error("localStorage came back")
	}
	if v := idbGet(t, p.StorageBucket(StorageKey{o, o}).IndexedDB(), "db"); v != nil {
		t.Error("IndexedDB came back")
	}
	p.Close()
	if _, err := p.Widgets(); err == nil {
		// the store was open: it stays returned, but closed
		if _, err := s.Create("X", widgets.Offline, nil, widgets.Made); err == nil {
			t.Error("write after profile Close")
		}
	}
	q := OpenInMemory()
	q.Close()
	if st, err := q.Widgets(); err == nil || st != nil {
		t.Errorf("Widgets after Close of an unopened store: %v %v", st, err)
	}
}

// A user can delete an app after restart before opening any containers.
func TestDeleteWidgetUnopenedContainer(t *testing.T) {
	dir := t.TempDir()
	p := open(t, dir)
	install := func() widgetid.ID {
		t.Helper()
		s, err := p.Widgets()
		if err != nil {
			t.Fatal(err)
		}
		w, err := s.InstallLibrary("pocket-garden", "Garden", widgets.Offline, nil)
		if err != nil {
			t.Fatal(err)
		}
		return w.ID
	}
	work := func() *Profile {
		t.Helper()
		c, err := p.Containers().Open("work")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	id := install()
	o := id.Origin()
	c := work()
	if err := c.LocalStorage(o).Set("save", "x"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := idbPut(t, c.StorageBucket(StorageKey{o, o}).IndexedDB(), "db", []byte("saves"), false); err != nil {
		t.Fatal(err)
	}
	p.Close()
	p = open(t, dir)
	defer p.Close()
	if err := p.DeleteWidget(id); err != nil {
		t.Fatal(err)
	}
	if install() != id {
		t.Fatal("library app ID changed")
	}
	c = work()
	if _, ok := c.LocalStorage(o).Get("save"); ok {
		t.Error("localStorage came back")
	}
	if v := idbGet(t, c.StorageBucket(StorageKey{o, o}).IndexedDB(), "db"); v != nil {
		t.Error("IndexedDB came back")
	}
}

func TestWidgetPackageStorageSurvivesRollback(t *testing.T) {
	p := OpenInMemory()
	defer p.Close()
	s, _ := p.Widgets()
	w, err := s.Create("Puzzle", widgets.Offline, nil, widgets.Made)
	if err != nil {
		t.Fatal(err)
	}
	publish := func(body string) *widgets.Package {
		t.Helper()
		if _, err := s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte(body)}}); err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := s.WritePackage(w.ID, &b); err != nil {
			t.Fatal(err)
		}
		pkg, err := widgets.ReadPackage(b.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return pkg
	}
	installed, err := s.InstallPackage(publish("first"))
	if err != nil {
		t.Fatal(err)
	}
	origin := installed.ID.Origin()
	bucket := StorageKey{origin, origin}
	if _, _, err = idbPut(t, p.StorageBucket(bucket).IndexedDB(), "game", []byte("level 7"), false); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		if got := idbGet(t, p.StorageBucket(bucket).IndexedDB(), "game"); string(got) != "level 7" {
			t.Fatal(string(got))
		}
	}
	next := publish("second")
	if err = s.UpdatePackage(installed.ID, 1, next); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err = s.Restore(installed.ID, 2, 1); err != nil {
		t.Fatal(err)
	}
	check()
	copy, err := s.InstallPackage(next)
	if err != nil {
		t.Fatal(err)
	}
	other := copy.ID.Origin()
	if got := idbGet(t, p.StorageBucket(StorageKey{other, other}).IndexedDB(), "game"); got != nil {
		t.Fatal("copy inherited save")
	}
}
