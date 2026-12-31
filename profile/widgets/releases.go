package widgets

import (
	"bytes"
	"cmp"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"browser/internal/widgetid"
)

// Each original app signs its own releases. A matching key proves continuity,
// never the real-world identity of the sender.
type packageInfo struct {
	PublicKey []byte `json:"publicKey,omitempty"`
	Release   int    `json:"release,omitempty"`
}

func (p *Package) Release() int { return p.header.Release }

// Releases (package format 3) are signed with ECDSA P-384 over SHA-384,
// with deterministic RFC 6979 signatures, so packing the same content
// twice gives the same package. (Format 2 used Ed25519, which NIST
// deprecated in 2026 and disallows for signing after 2027; only preview
// builds made such packages, and they are no longer accepted. ML-DSA-65
// can be added as a second signature later.)
const (
	signedVersion = 3
	// SigningKeyBytes is the size of a raw P-384 private key.
	SigningKeyBytes = 48
	publicKeyBytes  = 97 // uncompressed P-384 point
)

// The signed representation is independent of ZIP order and compression.
// encoding/json sorts map keys. Paths are restricted to ASCII by ValidPath.
func releaseDigest(h packageHeader, files map[string][]byte) [48]byte {
	h.Signature = nil
	hashes := make(map[string][32]byte, len(files))
	for path, data := range files {
		hashes[path] = sha256.Sum256(data)
	}
	data, _ := json.Marshal(struct {
		Header packageHeader
		Files  map[string][32]byte
	}{h, hashes})
	return sha512.Sum384(data)
}

// signRelease fills in the header's public key and signature for files
// with the raw P-384 private key.
func signRelease(h *packageHeader, files map[string][]byte, key []byte) error {
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P384(), key)
	if err != nil {
		return err
	}
	if h.PublicKey, err = priv.PublicKey.Bytes(); err != nil {
		return err
	}
	h.Version = signedVersion
	digest := releaseDigest(*h, files)
	h.Signature, err = priv.Sign(nil, digest[:], crypto.SHA384) // nil: RFC 6979
	return err
}

// newSigningKey returns a new random raw P-384 private key.
func newSigningKey() ([]byte, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return priv.Bytes()
}

func (p *Package) validSignature() bool {
	h := p.header
	if h.Version == 1 {
		return h.Release == 0 && len(h.PublicKey) == 0 && len(h.Signature) == 0
	}
	if h.Version != signedVersion || h.Release <= 0 || len(h.PublicKey) != publicKeyBytes || len(h.Signature) == 0 || len(h.Signature) > 128 {
		return false
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P384(), h.PublicKey)
	if err != nil {
		return false
	}
	digest := releaseDigest(h, p.files)
	return ecdsa.VerifyASN1(pub, digest[:], h.Signature)
}

// Keep the signing seed and publication counter outside undoable revisions.
// Exporting identical content twice produces the same release. Rolling back
// source and publishing it again after a change produces a newer release.
func (s *Store) signedSource(id widgetid.ID) (packageHeader, Change, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var h packageHeader
	c, err := s.offlineSourceLocked(id, Made)
	if err != nil {
		return h, c, err
	}
	w := s.ws[id]
	k := s.kvs[id]
	key := []byte("publication")
	var state struct {
		Key    []byte // raw P-384 private key
		Number int
		Last   []byte // releaseDigest of the last release
	}
	raw, ok, err := k.Get(key)
	if err != nil {
		return h, c, err
	}
	if ok && (json.Unmarshal(raw, &state) != nil || state.Number <= 0) {
		return h, c, errors.New("widgets: damaged publication record")
	}
	if len(state.Key) != SigningKeyBytes {
		// none yet, or a format 2 (Ed25519) record: a new key, while
		// release numbers keep increasing
		if state.Key, err = newSigningKey(); err != nil {
			return h, c, err
		}
		state.Last = nil
	}
	h = packageHeader{Kind: Offline, Name: w.Name, Icon: bytes.Clone(w.Icon)}
	if err = signRelease(&h, c.Write, state.Key); err != nil {
		return h, c, err
	}
	h.Signature = nil
	content := releaseDigest(h, c.Write)
	if !bytes.Equal(state.Last, content[:]) {
		state.Number++
		if state.Number <= 0 {
			return h, c, ErrLimit
		}
		state.Last = content[:]
		raw, err = json.Marshal(state)
		if err != nil {
			return h, c, err
		}
		tx := k.Begin()
		if err = tx.Put(key, raw); err != nil {
			tx.Rollback()
			return h, c, err
		}
		if err = tx.Commit(true); err != nil {
			return h, c, err
		}
	}
	h.Release = state.Number
	if err = signRelease(&h, c.Write, state.Key); err != nil {
		return h, c, err
	}
	return h, c, nil
}

type InstalledRelease struct {
	ID                widgetid.ID
	Name              string
	Revision, Release int
	SigningID         string
}

func (s *Store) InstalledRelease(id widgetid.ID) (InstalledRelease, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, r, err := s.importedLocked(id)
	if err != nil {
		return InstalledRelease{}, false
	}
	return InstalledRelease{id, s.ws[id].Name, n, r.Package.Release, fmt.Sprintf("%x", sha256.Sum256(r.Package.PublicKey))}, true
}

var ErrPackageMismatch = errors.New("widgets: incompatible or stale update")

func (s *Store) importedLocked(id widgetid.ID) (int, *revision, error) {
	w := s.ws[id]
	if w == nil || w.Source != Imported || w.Kind != Offline && w.Kind != Online {
		return 0, nil, ErrPackageMismatch
	}
	k, err := s.open(id)
	if err != nil {
		return 0, nil, err
	}
	n, err := current(k)
	if err != nil {
		return 0, nil, err
	}
	r, err := loadRev(k, n)
	if err != nil {
		return 0, nil, err
	}
	if r.Package == nil || len(r.Package.PublicKey) != publicKeyBytes {
		return 0, nil, ErrPackageMismatch
	}
	return n, r, nil
}

// MatchesPermissions reports whether an existing installation can keep
// its approved network settings for the requested release.
func (w *Widget) MatchesPermissions(kind Kind, servers []string) bool {
	return w.Kind == kind && slices.Equal(w.Servers, servers)
}

func (p *Package) updates(r *revision, w *Widget) bool {
	return p != nil && p.header.Version == signedVersion && bytes.Equal(p.header.PublicKey, r.Package.PublicKey) && p.Release() > r.Package.Release && w.MatchesPermissions(p.Kind(), p.header.Servers)
}

func (s *Store) PackageUpdates(p *Package) []InstalledRelease {
	if p == nil || p.Release() == 0 {
		return nil
	}
	var out []InstalledRelease
	for _, w := range s.List() {
		if w.Source != Imported {
			continue
		}
		s.mu.Lock()
		n, r, err := s.importedLocked(w.ID)
		if err == nil && p.updates(r, s.ws[w.ID]) {
			out = append(out, InstalledRelease{w.ID, s.ws[w.ID].Name, n, r.Package.Release, fmt.Sprintf("%x", sha256.Sum256(r.Package.PublicKey))})
		}
		s.mu.Unlock()
	}
	return out
}

// UpdatePackage replaces the complete file tree in one revision. Keep the
// installation ID, user preferences and storage. Recheck under the write lock.
func (s *Store) UpdatePackage(id widgetid.ID, expected int, p *Package) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, r, err := s.importedLocked(id)
	if err != nil {
		return err
	}
	if n != expected || !p.updates(r, s.ws[id]) {
		return ErrPackageMismatch
	}
	c := Change{Write: p.files, Author: "import", packageInfo: p.header.packageInfo, PreviewTests: []PreviewTest{}}
	for path := range r.Files {
		if _, ok := p.files[path]; !ok {
			c.Delete = append(c.Delete, path)
		}
	}
	if _, err = s.applyLocked(id, c); err != nil {
		return err
	}
	s.touchLocked(id)
	return nil
}

// SigningID identifies a release line without revealing the installation ID.
func (p *Package) SigningID() string {
	if p.Release() == 0 {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(p.header.PublicKey))
}

// InstalledCopies indexes signed apps by release line, most recently
// opened first. A renamed copy keeps its identity.
func (s *Store) InstalledCopies() map[string][]InstalledRelease {
	list := s.List()
	slices.SortStableFunc(list, func(a, b Widget) int { return cmp.Compare(b.LastOpened, a.LastOpened) })
	out := make(map[string][]InstalledRelease)
	for _, w := range list {
		if w.Source != Imported {
			continue
		}
		if info, ok := s.InstalledRelease(w.ID); ok {
			out[info.SigningID] = append(out[info.SigningID], info)
		}
	}
	return out
}

// OpenBundled reuses the saved copy even if a newer release is available.
// Updates always go through explicit review.
func (s *Store) OpenBundled(pkg *Package, icon []byte) (widgetid.ID, error) {
	if pkg == nil || pkg.Release() == 0 {
		return "", ErrPackageMismatch
	}
	s.firstUse.Lock()
	defer s.firstUse.Unlock()
	for _, copy := range s.InstalledCopies()[pkg.SigningID()] {
		if w, ok := s.Get(copy.ID); ok && w.MatchesPermissions(pkg.Kind(), pkg.header.Servers) {
			return copy.ID, nil
		}
	}
	w, err := s.InstallPackage(pkg)
	if err == nil && len(icon) == IconBytes {
		_ = s.SetIcon(w.ID, icon)
	}
	return w.ID, err
}
