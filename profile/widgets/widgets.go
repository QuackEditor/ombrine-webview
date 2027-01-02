// Package widgets keeps the files of the profile's widgets and games
// (docs/widgets.md): an index of the widgets, and one crash-safe
// key-value store per widget holding its files as content-addressed
// bodies, with the last changes kept for Undo.
//
// Layout under the store's directory (<profile>/widgets):
//
//	index.json     the widget list (written atomically)
//	<id>.kv        one profile/idb/kv store per widget
//
// Keys of a widget's store:
//
//	b/<sha256 hex>   a file body
//	r/<rev, 8 hex>   a revision: the file list (path -> body hash and
//	                 size), when and by whom it was made, and a note
//	cur              the current revision number
//
// A change writes the new bodies and the new revision in one kv
// transaction, so it is all or nothing. Undo moves "cur" back one
// revision; a change after an undo drops the undone revisions. At most
// MaxUndo earlier revisions are kept, and bodies no kept revision uses are
// deleted. Every limit is checked before anything is written.
//
// The widget's data (localStorage, IndexedDB) is not here: it is site
// storage keyed by the widget's origin, app://<id>.
package widgets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"browser/internal/widgetid"
	"browser/profile/idb/kv"
)

// Limits (docs/widgets.md, "Files, undo and limits").
const (
	MaxWidgets    = 200
	MaxFiles      = 500
	MaxTotalBytes = 20 << 20 // one widget's current files
	MaxFileBytes  = 10 << 20
	MaxPathBytes  = 256
	MaxNameRunes  = 64
	MaxServers    = 8
	MaxNoteRunes  = 200
	// MaxUndo is how many earlier revisions Undo can go back to.
	MaxUndo = 20
	// maxHistoryBytes bounds the bodies one widget keeps for Undo; the
	// oldest revisions go first when a change would exceed it.
	maxHistoryBytes = 3 * MaxTotalBytes

	maxIndexBytes = 4 << 20
)

// Kind is a widget's kind; it never changes.
type Kind string

const (
	// Offline widgets keep their data and never reach the network.
	Offline Kind = "offline"
	// Online widgets reach their approved servers and keep only their
	// settings.
	Online Kind = "online"
)

// Source says where a widget came from.
type Source string

const (
	Made     Source = "made"
	Imported Source = "imported"
	Library  Source = "library"
)

// Widget is one entry of the index.
type Widget struct {
	// Each revision has a distinct lifetime, even across undo or reinstall.
	invalidated chan struct{}
	Icon        []byte      `json:"icon,omitempty"` // 32×32 RGBA pixels
	Favorite    bool        `json:"favorite,omitempty"`
	LastOpened  int64       `json:"lastOpened,omitempty"`
	Tile        string      `json:"tile,omitempty"` // optional new-tab size
	ID          widgetid.ID `json:"id"`
	Name        string      `json:"name"`
	Kind        Kind        `json:"kind"`
	Servers     []string    `json:"servers,omitempty"` // online only; approved by the user
	Source      Source      `json:"source"`
	ShortName   string      `json:"short_name,omitempty"` // library widgets
	Created     time.Time   `json:"created"`
	Changed     time.Time   `json:"changed"`
}

// FileInfo describes one current file.
type FileInfo struct {
	Path string
	Size int64
	Hash string // SHA-256, hex
}

// Revision describes one kept revision, newest first in History.
type Revision struct {
	Release int
	Rev     int
	Time    time.Time
	Author  string // "user", "assistant", "mcp", "import", "library"
	Note    string
	Files   int
	Bytes   int64
}

// Change is one change to a widget's files, applied as one revision.
type Change struct {
	packageInfo  packageInfo
	Thumbnail    []byte        // local preview JPEG, never an app resource
	PreviewTests []PreviewTest // nil inherits the previous tests, empty clears them
	// IfCurrent binds an edit to the revision the editor opened.
	IfCurrent <-chan struct{}
	Write     map[string][]byte // path -> new content
	Delete    []string          // paths to remove
	Author    string
	Note      string
}

// Errors.
var (
	ErrNotFound    = errors.New("widgets: no such widget")
	ErrNoFile      = errors.New("widgets: no such file")
	ErrLimit       = errors.New("widgets: limit exceeded")
	ErrBadPath     = errors.New("widgets: invalid path")
	ErrBadName     = errors.New("widgets: invalid name")
	ErrBadKind     = errors.New("widgets: invalid kind or servers")
	ErrNothingUndo = errors.New("widgets: nothing to undo")
	ErrClosed      = errors.New("widgets: store closed")
)

// Store keeps the widgets of one profile.
type Store struct {
	firstUse sync.Mutex // serialize first launches from different tabs
	dir      string     // "" for a memory store
	mu       sync.Mutex
	ws       map[widgetid.ID]*Widget
	kvs      map[widgetid.ID]*kv.Store
	now      func() time.Time
	// closed is set by Close.
	closed bool
}

// Open opens (creating it if needed) the store in dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := newStore(dir)
	b, err := readLimited(filepath.Join(dir, "index.json"), maxIndexBytes)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		var list []*Widget
		if err := json.Unmarshal(b, &list); err != nil {
			// Never overwrite a damaged index: keep it aside and start
			// with an empty list (the widgets' stores stay on disk).
			aside := filepath.Join(dir, fmt.Sprintf("index.json.corrupt-%d", time.Now().UnixNano()))
			if rerr := os.Rename(filepath.Join(dir, "index.json"), aside); rerr != nil {
				return nil, fmt.Errorf("widgets: damaged index: %w", err)
			}
			return s, nil
		}
		for _, w := range list {
			if w == nil || !w.ID.Valid() || validKind(w.Kind, w.Servers) != nil || len(s.ws) >= MaxWidgets {
				continue // a damaged entry is dropped, never trusted
			}
			w.invalidated = make(chan struct{})
			s.ws[w.ID] = w
		}
	}
	return s, nil
}

// OpenMemory returns a store that never touches the disk (temporary
// profiles).
func OpenMemory() *Store { return newStore("") }

func newStore(dir string) *Store {
	return &Store{dir: dir, ws: map[widgetid.ID]*Widget{}, kvs: map[widgetid.ID]*kv.Store{}, now: time.Now}
}

// Close closes the widgets' stores.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var errs []error
	for _, k := range s.kvs {
		if err := k.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	s.kvs = nil
	return errors.Join(errs...)
}

// CleanName returns name without control, format (bidi) and surrounding
// space characters, cut to MaxNameRunes; "" if nothing is left.
func CleanName(name string) string { return cleanText(name, MaxNameRunes) }

// cleanText drops control and format characters and invalid UTF-8,
// keeps at most max runes and trims spaces.
func cleanText(name string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range name {
		if n == max {
			break
		}
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func validKind(k Kind, servers []string) error {
	switch k {
	case Offline:
		if len(servers) != 0 {
			return ErrBadKind
		}
	case Online:
		if len(servers) > MaxServers {
			return ErrBadKind
		}
		for _, sv := range servers {
			if !ValidServer(sv) {
				return ErrBadKind
			}
		}
	default:
		return ErrBadKind
	}
	return nil
}

// ValidServer reports whether s is an acceptable server entry: an exact
// https:// or wss:// origin in canonical form (lower-case, a port only
// if not 443), with no path, userinfo or wildcard (docs/widgets.md,
// "What leaves a widget").
func ValidServer(s string) bool {
	var rest string
	switch {
	case strings.HasPrefix(s, "https://"):
		rest = s[len("https://"):]
	case strings.HasPrefix(s, "wss://"):
		rest = s[len("wss://"):]
	default:
		return false
	}
	if rest == "" || len(rest) > 253+6 {
		return false
	}
	host, port := rest, ""
	if i := strings.LastIndexByte(rest, ':'); i >= 0 {
		host, port = rest[:i], rest[i+1:]
		if port == "" || len(port) > 5 || port[0] == '0' || strings.Trim(port, "0123456789") != "" {
			return false // digits only: Atoi would take "+443"
		}
		if n, err := strconv.Atoi(port); err != nil || n > 65535 || n == 443 {
			// 443 is the default of both schemes: the canonical origin
			// leaves it out, and servers are compared as origins
			return false
		}
	}
	if host == "" || host[0] == '.' || host[len(host)-1] == '.' || strings.Contains(host, "..") {
		return false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return false // no upper case, IP literals with brackets, userinfo or wildcards
		}
	}
	return true
}

// ValidPath reports whether p is an acceptable file path: at most
// MaxPathBytes of A-Z a-z 0-9 . _ - and /, relative, no empty, "." or
// ".." segment.
func ValidPath(p string) bool {
	if p == "" || len(p) > MaxPathBytes {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-' || c == '/') {
			return false
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// Create adds a new local widget with no files and returns it.
func (s *Store) Create(name string, kind Kind, servers []string, source Source) (Widget, error) {
	if source == Library {
		return Widget{}, errors.New("widgets: library widgets are installed with InstallLibrary")
	}
	return s.add(widgetid.NewLocal(), name, kind, servers, source, "", nil, nil)
}

// InstallLibrary adds a library widget with the ID of its short name.
// The caller has verified the package against the signed catalog.
func (s *Store) InstallLibrary(shortName, name string, kind Kind, servers []string) (Widget, error) {
	id, ok := widgetid.FromShortName(shortName)
	if !ok {
		return Widget{}, ErrBadName
	}
	return s.add(id, name, kind, servers, Library, shortName, nil, nil)
}

func (s *Store) add(id widgetid.ID, name string, kind Kind, servers []string, source Source, short string, initial *Change, icon []byte) (Widget, error) {
	name = CleanName(name)
	if name == "" {
		return Widget{}, ErrBadName
	}
	if err := validKind(kind, servers); err != nil {
		return Widget{}, err
	}
	switch source {
	case Made, Imported, Library:
	default:
		return Widget{}, errors.New("widgets: invalid source")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Widget{}, ErrClosed
	}
	if len(s.ws) >= MaxWidgets {
		return Widget{}, ErrLimit
	}
	if _, dup := s.ws[id]; dup {
		return Widget{}, errors.New("widgets: already installed")
	}
	// A library ID is the same at every install: files left by a delete
	// that was cut short (index saved, file not yet removed) must not
	// come back.
	if k := s.kvs[id]; k != nil {
		k.Close()
		delete(s.kvs, id)
	}
	if s.dir != "" {
		if err := os.Remove(s.kvPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Widget{}, err
		}
	}
	now := s.now()
	w := &Widget{invalidated: make(chan struct{}), ID: id, Name: name, Kind: kind, Servers: append([]string(nil), servers...), Source: source, ShortName: short, Created: now, Changed: now}
	w.Icon = bytes.Clone(icon)
	s.ws[id] = w
	// Publish a new installation only after the complete first revision is durable.
	var err error
	if initial != nil {
		_, err = s.applyLocked(id, *initial)
	}
	if err == nil {
		err = s.saveIndexLocked()
	}
	if err != nil {
		delete(s.ws, id)
		if k := s.kvs[id]; k != nil {
			k.Close()
			delete(s.kvs, id)
			if s.dir != "" {
				_ = os.Remove(s.kvPath(id))
			}
		}
		return Widget{}, err
	}
	return w.clone(), nil
}

func (w *Widget) invalidate() {
	close(w.invalidated)
	w.invalidated = make(chan struct{})
}

// Invalidated closes on file or server changes and on deletion.
func (w Widget) Invalidated() <-chan struct{} { return w.invalidated }

func (w *Widget) clone() Widget {
	c := *w
	c.Icon = bytes.Clone(w.Icon)
	c.Servers = append([]string(nil), w.Servers...)
	return c
}

// List returns the widgets, oldest first.
func (s *Store) List() []Widget {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Widget, 0, len(s.ws))
	for _, w := range s.ws {
		out = append(out, w.clone())
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.Before(out[j].Created)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns one widget.
func (s *Store) Get(id widgetid.ID) (Widget, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.ws[id]
	if !ok {
		return Widget{}, false
	}
	return w.clone(), true
}

// Rename changes a widget's name.
func (s *Store) Rename(id widgetid.ID, name string) error {
	name = CleanName(name)
	if name == "" {
		return ErrBadName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	w, ok := s.ws[id]
	if !ok {
		return ErrNotFound
	}
	old := w.Name
	w.Name = name
	if err := s.saveIndexLocked(); err != nil {
		w.Name = old
		return err
	}
	return nil
}

// SetTile chooses a live tile size or the ordinary shortcut ("").
func (s *Store) SetTile(id widgetid.ID, size string) error {
	switch size {
	case "", "small", "wide", "large":
	default:
		return ErrLimit
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	w := s.ws[id]
	if w == nil {
		return ErrNotFound
	}
	old := w.Tile
	w.Tile = size
	if err := s.saveIndexLocked(); err != nil {
		w.Tile = old
		return err
	}
	return nil
}

// SetServers replaces an online widget's servers. The caller has the
// user's approval of the new list (a browser prompt, never an agent).
func (s *Store) SetServers(id widgetid.ID, servers []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	w, ok := s.ws[id]
	if !ok {
		return ErrNotFound
	}
	if w.Kind != Online || validKind(Online, servers) != nil {
		return ErrBadKind
	}
	old := w.Servers
	w.Servers = append([]string(nil), servers...)
	if err := s.saveIndexLocked(); err != nil {
		w.Servers = old
		return err
	}
	w.invalidate()
	return nil
}

// Delete removes a widget and all its files and revisions.
func (s *Store) Delete(id widgetid.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	w, ok := s.ws[id]
	if !ok {
		return ErrNotFound
	}
	delete(s.ws, id)
	if err := s.saveIndexLocked(); err != nil {
		s.ws[id] = w
		return err
	}
	close(w.invalidated)
	if k := s.kvs[id]; k != nil {
		k.Close()
		delete(s.kvs, id)
	}
	if s.dir != "" {
		if err := os.Remove(s.kvPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Store) kvPath(id widgetid.ID) string { return filepath.Join(s.dir, string(id)+".kv") }

// open returns the widget's kv store (s.mu held).
func (s *Store) open(id widgetid.ID) (*kv.Store, error) {
	if s.closed {
		return nil, ErrClosed
	}
	if _, ok := s.ws[id]; !ok {
		return nil, ErrNotFound
	}
	if k := s.kvs[id]; k != nil {
		return k, nil
	}
	opts := kv.Options{MaxValueSize: MaxFileBytes, MaxRecordSize: MaxTotalBytes + (1 << 20)}
	var k *kv.Store
	if s.dir == "" {
		k = kv.OpenMemory(opts)
	} else {
		var err error
		if k, err = kv.Open(s.kvPath(id), opts); err != nil {
			return nil, err
		}
	}
	s.kvs[id] = k
	return k, nil
}

// revision is the stored form of a revision.
// PreviewTest is a portable assertion for a disposable offline preview.
// It is revision metadata, never a file accessible to the app.
type PreviewTest struct {
	Steps  []PreviewInput
	Expect string
}

type PreviewInput struct {
	Click, Key string
	Wait       int
}

const MaxPreviewTests = 3

type revision struct {
	Package   *packageInfo       `json:"package,omitempty"`
	Thumbnail []byte             `json:"thumb,omitempty"`
	Tests     []PreviewTest      `json:"tests,omitempty"`
	Time      time.Time          `json:"t"`
	Author    string             `json:"a,omitempty"`
	Note      string             `json:"n,omitempty"`
	Files     map[string]fileRef `json:"f"`
}

type fileRef struct {
	Hash string `json:"h"`
	Size int64  `json:"s"`
}

var curKey = []byte("cur")

func revKey(n int) []byte     { return []byte(fmt.Sprintf("r/%08x", n)) }
func bodyKey(h string) []byte { return []byte("b/" + h) }

func current(k *kv.Store) (int, error) {
	v, ok, err := k.Get(curKey)
	if err != nil || !ok {
		return 0, err
	}
	n, err := strconv.Atoi(string(v))
	if err != nil || n < 0 {
		return 0, errors.New("widgets: damaged revision pointer")
	}
	return n, nil
}

func loadRev(k *kv.Store, n int) (*revision, error) {
	if n == 0 {
		return &revision{Files: map[string]fileRef{}}, nil
	}
	v, ok, err := k.Get(revKey(n))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("widgets: missing revision")
	}
	var r revision
	if err := json.Unmarshal(v, &r); err != nil || r.Files == nil || len(r.Files) > MaxFiles {
		return nil, errors.New("widgets: damaged revision")
	}
	return &r, nil
}

// keptRevs lists the revision numbers in the store, ascending.
func keptRevs(k *kv.Store) []int {
	var out []int
	k.Ascend([]byte("r/"), []byte("r0"), func(key []byte) bool {
		if n, err := strconv.ParseInt(string(key[2:]), 16, 64); err == nil && n > 0 {
			out = append(out, int(n))
		}
		return len(out) < 4*MaxUndo // bounded even for a damaged store
	})
	return out
}

// PreviewTests reads the assertions saved with the current source.
func (s *Store) PreviewTests(id widgetid.ID) ([]PreviewTest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return nil, err
	}
	n, err := current(k)
	if err != nil {
		return nil, err
	}
	r, err := loadRev(k, n)
	if err != nil {
		return nil, err
	}
	return r.Tests, nil
}

// Files lists the current files, sorted by path.
func (s *Store) Files(id widgetid.ID) ([]FileInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return nil, err
	}
	n, err := current(k)
	if err != nil {
		return nil, err
	}
	r, err := loadRev(k, n)
	if err != nil {
		return nil, err
	}
	out := make([]FileInfo, 0, len(r.Files))
	for p, f := range r.Files {
		out = append(out, FileInfo{Path: p, Size: f.Size, Hash: f.Hash})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// Manifest reads only the fields needed to launch an app. Installation
// metadata, including the approved server list, comes from the index.
type Manifest struct {
	Start string   `json:"start"`
	Sizes []string `json:"sizes"`
}

func (s *Store) Manifest(id widgetid.ID) Manifest {
	var m Manifest
	raw, err := s.ReadFile(id, "widget.json")
	if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, &m) != nil {
		m = Manifest{}
	}
	if !ValidPath(m.Start) {
		m.Start = "index.html"
	}
	return m
}

// ReadFile returns a current file's content.
func (s *Store) ReadFile(id widgetid.ID, path string) ([]byte, error) {
	if !ValidPath(path) {
		return nil, ErrNoFile
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return nil, err
	}
	n, err := current(k)
	if err != nil {
		return nil, err
	}
	r, err := loadRev(k, n)
	if err != nil {
		return nil, err
	}
	f, ok := r.Files[path]
	if !ok {
		return nil, ErrNoFile
	}
	v, ok, err := k.Get(bodyKey(f.Hash))
	if err != nil {
		return nil, err
	}
	if !ok || int64(len(v)) != f.Size {
		return nil, errors.New("widgets: damaged file body")
	}
	return v, nil
}

// Revision returns the current revision number (0: no files yet).
func (s *Store) Revision(id widgetid.ID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return 0, err
	}
	return current(k)
}

// CanUndo checks the revision keys without decoding the entire file history.
func (s *Store) CanUndo(id widgetid.ID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return false
	}
	cur, err := current(k)
	if err != nil {
		return false
	}
	revs := keptRevs(k)
	return len(revs) > 0 && revs[0] < cur
}

// History lists the current revision and the ones Undo can go back to,
// newest first.
func (s *Store) History(id widgetid.ID) ([]Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return nil, err
	}
	cur, err := current(k)
	if err != nil {
		return nil, err
	}
	var out []Revision
	revs := keptRevs(k)
	for i := len(revs) - 1; i >= 0; i-- {
		n := revs[i]
		if n > cur {
			continue
		}
		r, err := loadRev(k, n)
		if err != nil {
			return nil, err
		}
		var bytes int64
		for _, f := range r.Files {
			bytes += f.Size
		}
		release := 0
		if r.Package != nil {
			release = r.Package.Release
		}
		out = append(out, Revision{Release: release, Rev: n, Time: r.Time, Author: r.Author, Note: r.Note, Files: len(r.Files), Bytes: bytes})
	}
	return out, nil
}

// Apply makes c the widget's next revision and returns its number. All
// limits are checked first; on any error nothing changes.
func (s *Store) Apply(id widgetid.ID, c Change) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.applyLocked(id, c)
	if err == nil {
		s.touchLocked(id)
	}
	return n, err
}

func (s *Store) applyLocked(id widgetid.ID, c Change) (int, error) {
	if len(c.Thumbnail) > MaxThumbnail {
		return 0, ErrLimit
	}
	if len(c.Write)+len(c.Delete) == 0 {
		return 0, errors.New("widgets: empty change")
	}
	if len(c.Write) > MaxFiles || len(c.Delete) > MaxFiles {
		return 0, ErrLimit
	}
	for p, b := range c.Write {
		if !ValidPath(p) {
			return 0, fmt.Errorf("%w: %q", ErrBadPath, p)
		}
		if len(b) > MaxFileBytes {
			return 0, fmt.Errorf("%w: %s is over %d MiB", ErrLimit, p, MaxFileBytes>>20)
		}
	}
	for _, p := range c.Delete {
		if !ValidPath(p) {
			return 0, fmt.Errorf("%w: %q", ErrBadPath, p)
		}
	}
	if len(c.PreviewTests) > MaxPreviewTests {
		return 0, ErrLimit
	}
	for _, check := range c.PreviewTests {
		if len(check.Steps) > 6 || len(check.Expect) > 256 || strings.TrimSpace(check.Expect) == "" {
			return 0, ErrLimit
		}
		for _, step := range check.Steps {
			if len(step.Click) > 256 || len(step.Key) > 32 || step.Wait < 0 || step.Wait > 1000 {
				return 0, ErrLimit
			}
		}
	}
	note := cleanText(c.Note, MaxNoteRunes)

	if c.IfCurrent != nil {
		if w := s.ws[id]; w == nil || w.Invalidated() != c.IfCurrent {
			return 0, errors.New("widgets: app changed since editing started")
		}
	}
	k, err := s.open(id)
	if err != nil {
		return 0, err
	}
	cur, err := current(k)
	if err != nil {
		return 0, err
	}
	base, err := loadRev(k, cur)
	if err != nil {
		return 0, err
	}
	if c.PreviewTests == nil {
		c.PreviewTests = base.Tests
	}
	next := &revision{Thumbnail: c.Thumbnail, Time: s.now().UTC(), Author: c.Author, Note: note, Tests: c.PreviewTests, Files: make(map[string]fileRef, len(base.Files)+len(c.Write))}
	if c.packageInfo.Release > 0 {
		next.Package = &c.packageInfo
	}
	for p, f := range base.Files {
		next.Files[p] = f
	}
	for _, p := range c.Delete {
		if _, ok := next.Files[p]; !ok {
			return 0, fmt.Errorf("%w: %s", ErrNoFile, p)
		}
		delete(next.Files, p)
	}
	newBodies := map[string][]byte{}
	for p, b := range c.Write {
		sum := sha256.Sum256(b)
		h := hex.EncodeToString(sum[:])
		next.Files[p] = fileRef{Hash: h, Size: int64(len(b))}
		if !k.Has(bodyKey(h)) {
			newBodies[h] = b
		}
	}
	return s.commitRevision(k, cur, next, newBodies)
}

// Restore copies a retained checkpoint into a new revision. The current
// version stays available for Undo. Reject stale version pickers.
func (s *Store) Restore(id widgetid.ID, expected, target int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return 0, err
	}
	cur, err := current(k)
	if err != nil {
		return 0, err
	}
	if cur != expected || target <= 0 || target >= cur || !k.Has(revKey(target)) {
		return 0, ErrNothingUndo
	}
	next, err := loadRev(k, target)
	if err != nil {
		return 0, err
	}
	for path, f := range next.Files {
		if !ValidPath(path) || f.Size < 0 || f.Size > MaxFileBytes || !k.Has(bodyKey(f.Hash)) {
			return 0, errors.New("widgets: damaged revision")
		}
	}
	next.Time = s.now().UTC()
	next.Author = "user"
	next.Note = ""
	n, err := s.commitRevision(k, cur, next, nil)
	if err == nil {
		s.touchLocked(id)
	}
	return n, err
}

// commitRevision writes a validated set of file references (s.mu held).
func (s *Store) commitRevision(k *kv.Store, cur int, next *revision, newBodies map[string][]byte) (int, error) {
	if len(next.Files) > MaxFiles {
		return 0, fmt.Errorf("%w: more than %d files", ErrLimit, MaxFiles)
	}
	var total int64
	for _, f := range next.Files {
		total += f.Size
	}
	if total > MaxTotalBytes {
		return 0, fmt.Errorf("%w: more than %d MiB of files", ErrLimit, MaxTotalBytes>>20)
	}
	if err := fileDirClash(next.Files); err != nil {
		return 0, err
	}
	rec, err := json.Marshal(next)
	if err != nil {
		return 0, err
	}

	// Revisions kept after this change: those up to cur (an undo drops
	// the ones above it), the newest MaxUndo of them, and fewer if their
	// bodies would take more than maxHistoryBytes.
	all := keptRevs(k)
	var keep []int
	for _, n := range all {
		if n <= cur {
			keep = append(keep, n)
		}
	}
	if len(keep) > MaxUndo {
		keep = keep[len(keep)-MaxUndo:]
	}
	nextN := cur + 1
	if len(all) > 0 && all[len(all)-1] >= nextN {
		nextN = all[len(all)-1] + 1 // never reuse a number of an undone revision
	}
	revs := map[int]*revision{nextN: next}
	for _, n := range keep {
		r, err := loadRev(k, n)
		if err != nil {
			return 0, err
		}
		revs[n] = r
	}
	for len(keep) > 0 && historyBytes(revs) > maxHistoryBytes {
		delete(revs, keep[0])
		keep = keep[1:]
	}
	used := map[string]bool{}
	for _, r := range revs {
		for _, f := range r.Files {
			used[f.Hash] = true
		}
	}

	tx := k.Begin()
	for h, b := range newBodies {
		if err := tx.Put(bodyKey(h), b); err != nil {
			tx.Rollback()
			return 0, err
		}
	}
	if err := tx.Put(revKey(nextN), rec); err != nil {
		tx.Rollback()
		return 0, err
	}
	for _, n := range all {
		if _, ok := revs[n]; !ok {
			tx.Delete(revKey(n))
		}
	}
	var drop [][]byte
	k.Ascend([]byte("b/"), []byte("b0"), func(key []byte) bool {
		if !used[string(key[2:])] {
			drop = append(drop, append([]byte(nil), key...))
		}
		return true
	})
	for _, key := range drop {
		tx.Delete(key)
	}
	if err := tx.Put(curKey, []byte(strconv.Itoa(nextN))); err != nil {
		tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(true); err != nil {
		return 0, err
	}
	return nextN, nil
}

// fileDirClash refuses a set of paths where one file's path is a
// directory of another ("a" and "a/b"), which no file system can serve.
func fileDirClash[T any](files map[string]T) error {
	for p := range files {
		for i := 0; i < len(p); i++ {
			if p[i] == '/' {
				if _, ok := files[p[:i]]; ok {
					return fmt.Errorf("%w: %s is both a file and a folder", ErrBadPath, p[:i])
				}
			}
		}
	}
	return nil
}

func historyBytes(revs map[int]*revision) int64 {
	seen := map[string]bool{}
	var n int64
	for _, r := range revs {
		for _, f := range r.Files {
			if !seen[f.Hash] {
				seen[f.Hash] = true
				n += f.Size
			}
		}
	}
	return n
}

// Undo goes back to the revision before the current one, if it is
// still kept. It changes files only.
func (s *Store) Undo(id widgetid.ID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return 0, err
	}
	cur, err := current(k)
	if err != nil {
		return 0, err
	}
	prev := -1
	for _, n := range keptRevs(k) {
		if n < cur {
			prev = n
		}
	}
	// The initial installation is the baseline. Revision zero has no
	// entry point and would strand the user's data in an unopenable app.
	if prev < 0 {
		return 0, ErrNothingUndo
	}
	tx := k.Begin()
	if err := tx.Put(curKey, []byte(strconv.Itoa(prev))); err != nil {
		tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(true); err != nil {
		return 0, err
	}
	s.touchLocked(id)
	return prev, nil
}

// touchLocked records a change time in the index (s.mu held). A failed
// index write only loses the time.
func (s *Store) touchLocked(id widgetid.ID) {
	if w := s.ws[id]; w != nil {
		w.invalidate()
		w.Changed = s.now()
		_ = s.saveIndexLocked()
	}
}

func (s *Store) saveIndexLocked() error {
	if s.dir == "" {
		return nil
	}
	list := make([]*Widget, 0, len(s.ws))
	for _, w := range s.ws {
		list = append(list, w)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	if len(b) > maxIndexBytes {
		return ErrLimit
	}
	return writeAtomic(filepath.Join(s.dir, "index.json"), b)
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("widgets: %s is too large", filepath.Base(path))
	}
	b := make([]byte, st.Size())
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, err
	}
	return b, nil
}
