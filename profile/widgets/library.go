package widgets

import (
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
	k, err := s.open(id)
	if err != nil {
		return Change{}, err
	}
	if s.ws[id].Kind != Offline || s.ws[id].Source != Made {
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
	w, err := s.Create(name, Offline, nil, Made)
	if err != nil {
		return Widget{}, err
	}
	if _, err = s.Apply(w.ID, source); err != nil {
		_ = s.Delete(w.ID)
		return Widget{}, err
	}
	w, _ = s.Get(w.ID)
	return w, nil
}
