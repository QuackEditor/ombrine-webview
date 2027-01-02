package profile

import (
	"path/filepath"
	"strings"
	"sync"

	"browser/internal/widgetid"
	"browser/profile/widgets"
)

// Widgets and games (docs/widgets.md): the profile keeps their files in
// profile/widgets, and their data in normal site storage keyed by the
// widget's origin, app://<id>, with these differences from websites:
//
//   - their buckets and localStorage areas are never evicted to make room
//     for websites (Bucket.protected);
//   - an offline widget's storage is capped at WidgetDataQuota; an online
//     widget keeps only settings: no IndexedDB, Cache API or service
//     worker storage, and WidgetSettingsUnits of localStorage;
//   - ClearAllSiteData (and so "Clear on exit") skips widget data, which
//     ClearWidgetData clears.
const (
	// WidgetDataQuota is an offline widget's IndexedDB and Cache API
	// storage.
	WidgetDataQuota = 256 << 20
	// WidgetSettingsUnits is an online widget's localStorage: 8 Ki UTF-16
	// code units, 16 KiB.
	WidgetSettingsUnits = 8 << 10
)

// isWidgetOrigin reports whether a serialized origin is a widget's,
// app://<id>, whether or not the widget is installed.
func isWidgetOrigin(origin string) bool {
	id, ok := strings.CutPrefix(origin, widgetid.Scheme+"://")
	return ok && widgetid.Valid(id)
}

type widgetStore struct {
	mu     sync.Mutex
	store  *widgets.Store
	err    error
	closed bool
}

// Widgets returns the profile's widget file store, opened on first use.
// Containers share their profile's widgets (the list is the same in
// every container; the data is per container). In-memory profiles get a
// store that never touches the disk.
func (p *Profile) Widgets() (*widgets.Store, error) {
	root := p
	if p.parent != nil {
		root = p.parent
	}
	ws := &root.widgets
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.store == nil && ws.err == nil {
		if ws.closed {
			return nil, widgets.ErrClosed
		}
		if root.dir == "" {
			ws.store = widgets.OpenMemory()
		} else {
			ws.store, ws.err = widgets.Open(filepath.Join(root.dir, "widgets"))
		}
	}
	return ws.store, ws.err
}

// widgetKind returns the kind of the installed widget whose origin this
// is (ok false: not a widget origin or not installed).
func (p *Profile) widgetKind(origin string) (widgets.Kind, bool) {
	if !isWidgetOrigin(origin) {
		return "", false
	}
	s, err := p.Widgets()
	if err != nil || s == nil {
		return "", false
	}
	w, ok := s.Get(widgetid.ID(strings.TrimPrefix(origin, widgetid.Scheme+"://")))
	if !ok {
		return "", false
	}
	return w.Kind, true
}

// widgetOffline reports whether origin is an installed offline widget's.
// Online widgets, and widget origins with no installed widget, get only
// settings storage.
func (p *Profile) widgetOffline(origin string) bool {
	k, ok := p.widgetKind(origin)
	return ok && k == widgets.Offline
}

// closeWidgets closes the widget store if it was opened (root profiles).
func (p *Profile) closeWidgets() error {
	ws := &p.widgets
	ws.mu.Lock()
	defer ws.mu.Unlock()
	ws.closed = true // never opened just to be closed, nor after
	if ws.store == nil {
		return nil
	}
	return ws.store.Close()
}

// DeleteWidget deletes a widget with its files and its data in this
// profile and every container (docs/widgets.md: Delete says what data
// is lost). A library widget installed again starts empty.
func (p *Profile) DeleteWidget(id widgetid.ID) error {
	root := p
	if p.parent != nil {
		root = p.parent
	}
	s, err := root.Widgets()
	if err != nil {
		return err
	}
	if err := s.Delete(id); err != nil {
		return err
	}
	o := id.Origin()
	root.clearOriginData(o)
	if cs := root.Containers(); cs != nil {
		// every container, opened or not: its data would otherwise
		// come back when a library widget is installed again
		for _, c := range cs.List() {
			if cp, err := cs.Open(c.ID); err == nil {
				cp.clearOriginData(o)
			}
		}
	}
	notifyClearData()
	return nil
}

// ClearWidgetData deletes the data of every widget (all app:// buckets
// and localStorage areas) in this profile or container: the "Data of
// widgets and games" choice of Clear browsing data. Widget files stay.
func (p *Profile) ClearWidgetData() {
	p.sm.wipeMatching(func(k StorageKey) bool { return isWidgetOrigin(k.Origin) })
	p.storage.clearMatching(func(top, origin string) bool { return isWidgetOrigin(origin) })
	notifyClearData()
}
