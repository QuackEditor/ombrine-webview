package widgets

import (
	"bytes"
	"time"

	"browser/internal/widgetid"
)

// Library preferences belong to the installation, independently of revisions.
func (s *Store) SetFavorite(id widgetid.ID, favorite bool) error {
	return s.updateLibrary(id, func(w *Widget) { w.Favorite = favorite })
}

func (s *Store) MarkOpened(id widgetid.ID) error {
	return s.updateLibrary(id, func(w *Widget) { w.LastOpened = time.Now().UnixMilli() })
}

func (s *Store) updateLibrary(id widgetid.ID, apply func(*Widget)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	w := s.ws[id]
	if w == nil {
		return ErrNotFound
	}
	old := *w
	apply(w)
	if err := s.saveIndexLocked(); err != nil {
		*w = old
		return err
	}
	return nil
}

// OfflineSource snapshots one revision under the store lock. Never include
// settings, site data, chat history or the installation's identity.
func (s *Store) OfflineSource(id widgetid.ID) (Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.offlineSourceLocked(id, Made)
}

func (s *Store) offlineSourceLocked(id widgetid.ID, expected Source) (Change, error) {
	k, err := s.open(id)
	if err != nil {
		return Change{}, err
	}
	if s.ws[id].Kind != Offline || s.ws[id].Source != expected {
		return Change{}, ErrBadKind
	}
	n, err := current(k)
	if err != nil {
		return Change{}, err
	}
	r, err := loadRev(k, n)
	if err != nil {
		return Change{}, err
	}
	c := Change{Write: make(map[string][]byte), PreviewTests: r.Tests}
	for path, f := range r.Files {
		data, ok, err := k.Get(bodyKey(f.Hash))
		if err != nil {
			return Change{}, err
		}
		if !ok || int64(len(data)) != f.Size || !ValidPath(path) {
			return Change{}, ErrNoFile
		}
		c.Write[path] = data
	}
	if _, ok := c.Write["index.html"]; !ok {
		return Change{}, ErrNoFile
	}
	return c, nil
}

func (s *Store) Duplicate(id widgetid.ID, name string) (Widget, error) {
	source, err := s.OfflineSource(id)
	if err != nil {
		return Widget{}, err
	}
	w, ok := s.Get(id)
	if !ok {
		return Widget{}, ErrNotFound
	}
	return s.add(widgetid.NewLocal(), name, Offline, nil, Made, "", &source, w.Icon)
}

const MaxThumbnail = 24 << 10
const IconBytes = 32 * 32 * 4

func (s *Store) SetIcon(id widgetid.ID, rgba []byte) error {
	if len(rgba) != 0 && len(rgba) != IconBytes {
		return ErrLimit
	}
	return s.updateLibrary(id, func(w *Widget) { w.Icon = bytes.Clone(rgba) })
}

func (s *Store) Thumbnail(id widgetid.ID) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.open(id)
	if err != nil {
		return nil
	}
	n, err := current(k)
	if err != nil {
		return nil
	}
	r, err := loadRev(k, n)
	if err != nil || len(r.Thumbnail) > MaxThumbnail {
		return nil
	}
	return r.Thumbnail
}

// CopyImported starts a separate local history from the exact import the
// editor validated. Never inherit publisher identity, tests or app data.
func (s *Store) CopyImported(id widgetid.ID, base <-chan struct{}, name string) (Widget, error) {
	s.mu.Lock()
	w := s.ws[id]
	if w == nil || w.Invalidated() != base {
		s.mu.Unlock()
		return Widget{}, ErrNotFound
	}
	src, err := s.offlineSourceLocked(id, Imported)
	icon := bytes.Clone(w.Icon)
	s.mu.Unlock()
	if err != nil {
		return Widget{}, err
	}
	return s.add(widgetid.NewLocal(), name, Offline, nil, Made, "", &Change{Write: src.Write, Author: "user"}, icon)
}
