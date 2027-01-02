// Package appcatalog verifies a static collection of library app releases.
package appcatalog

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"browser/internal/brand"
	"browser/internal/updates"
	"browser/internal/widgetid"
	"browser/netload"
	"browser/profile/widgets"
)

type Trust struct {
	Base string `json:"base"`
	RSA  []byte `json:"rsa"`
	ML   []byte `json:"ml,omitempty"`
}
type Entry struct {
	Slug        string   `json:"slug"`
	Category    string   `json:"category,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Publisher   string   `json:"publisher"`
	Description string   `json:"description"`
	Name        string   `json:"name"`
	SigningID   string   `json:"signingID"`
	Release     int      `json:"release"`
	Size        int      `json:"size"`
	Digest      string   `json:"sha256"`
	Kind        string   `json:"kind,omitempty"`
	Servers     []string `json:"servers,omitempty"`
}

type Catalog struct {
	Schema   int       `json:"schema"`
	Sequence uint64    `json:"sequence"`
	Issued   time.Time `json:"issued"`
	Expires  time.Time `json:"expires"`
	Apps     []Entry   `json:"apps"`
}

var ErrInvalid = errors.New("invalid or stale app catalogue")

func validCatalogKind(kind widgets.Kind, servers []string) error {
	switch kind {
	case widgets.Offline:
		if len(servers) != 0 {
			return ErrInvalid
		}
	case widgets.Online:
		if len(servers) > widgets.MaxServers {
			return ErrInvalid
		}
		for _, s := range servers {
			if !widgets.ValidServer(s) {
				return ErrInvalid
			}
		}
	default:
		return ErrInvalid
	}
	return nil
}

func clean(s string, n int) bool {
	return len(s) > 0 && len(s) <= n && strings.TrimSpace(s) == s && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}

func (c Catalog) Valid() bool {
	if c.Schema != 1 || c.Sequence == 0 || c.Issued.IsZero() || !c.Expires.After(c.Issued) || c.Expires.Sub(c.Issued) > 90*24*time.Hour || len(c.Apps) > 120 {
		return false
	}
	names, keys := map[string]bool{}, map[string]bool{}
	for _, a := range c.Apps {
		if a.Icon != "" {
			b, err := base64.StdEncoding.DecodeString(a.Icon)
			if err != nil || len(b) > 4096 {
				return false
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
			if err != nil || cfg.Width != cfg.Height || cfg.Width > 128 || cfg.Width < 32 {
				return false
			}
		}
		if a.Category != "" && a.Category != "creative" && a.Category != "productivity" && a.Category != "games" {
			return false
		}
		kind := widgets.Kind(a.Kind)
		if kind == "" {
			kind = widgets.Offline
		}
		if validCatalogKind(kind, a.Servers) != nil {
			return false
		}
		if !widgetid.ValidShortName(a.Slug) || names[a.Slug] || keys[a.SigningID] || !clean(a.Name, 256) || !clean(a.Publisher, 160) || !clean(a.Description, 640) || !updates.ValidDigest(a.SigningID) || !updates.ValidDigest(a.Digest) || a.Release <= 0 || a.Size <= 0 || a.Size > widgets.MaxPackageBytes {
			return false
		}
		names[a.Slug], keys[a.SigningID] = true, true
	}
	return true
}

type envelope struct{ Data, Signature []byte }
type Source struct {
	base, cache string
	local       bool
	bundled     bool
	rsa         *rsa.PublicKey
	ml          *mldsa.PublicKey
	mu          sync.RWMutex
	current     *Catalog
	digest      string
}

func read(f *os.File, limit int) ([]byte, error) {
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > int64(limit) {
		return nil, ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, ErrInvalid
	}
	return b, nil
}

// ValidBase reports whether base is "." (files beside the trust
// configuration) or an https URL with a host and no userinfo, query or
// fragment.
func ValidBase(base string) bool {
	if base == "." {
		return true
	}
	u, err := url.Parse(base)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

// Open takes operator-supplied trust configuration. Nothing in a downloaded
// catalogue can supply a key, a path or a network destination.
func Open(path, profileDir string) (*Source, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, err := read(f, netload.ReleaseLimit)
	var t Trust
	if err != nil || !updates.DecodeMetadata(data, &t) {
		return nil, ErrInvalid
	}
	return open(t, filepath.Dir(path), profileDir)
}

// OfficialBase is where the official catalogue is published.
const OfficialBase = "https://apps." + brand.Host + "/catalog/"

// OpenOfficial opens the official catalogue at OfficialBase, signed with
// the pinned release key. It is used when the operator configures no
// other catalogue. Nothing is fetched until the catalogue is refreshed.
func OpenOfficial(profileDir string) (*Source, error) {
	k, err := updates.ReleaseKey()
	if err != nil {
		return nil, ErrInvalid
	}
	return open(Trust{Base: OfficialBase, RSA: x509.MarshalPKCS1PublicKey(k)}, "", profileDir)
}

// open builds a source from trust configuration. dir holds the files of a
// local catalogue (base "."); it is empty for built-in configuration,
// which must name an https base.
func open(t Trust, dir, profileDir string) (*Source, error) {
	key, err := x509.ParsePKCS1PublicKey(t.RSA)
	if err != nil || key.N.BitLen() != 4096 {
		return nil, ErrInvalid
	}
	// The ML-DSA key is optional: without one, the catalogue needs only
	// the RSA signature (catalogues are signed with the release key).
	var ml *mldsa.PublicKey
	if len(t.ML) > 0 {
		if ml, err = mldsa.NewPublicKey(mldsa.MLDSA87(), t.ML); err != nil {
			return nil, ErrInvalid
		}
	}
	s := &Source{rsa: key, ml: ml}
	if !ValidBase(t.Base) {
		return nil, ErrInvalid
	}
	if t.Base == "." {
		if dir == "" {
			return nil, ErrInvalid
		}
		s.local = true
		s.base = dir
	} else {
		u, _ := url.Parse(t.Base)
		s.base = strings.TrimRight(u.String(), "/") + "/"
	}
	if profileDir != "" {
		s.cache = filepath.Join(profileDir, "app-catalog-"+updates.Digest(slices.Concat(t.RSA, t.ML))+".json")
		f, err := os.Open(s.cache)
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		if err != nil {
			return nil, err
		}
		raw, err := read(f, 3*netload.ReleaseLimit)
		var e envelope
		if err != nil || json.Unmarshal(raw, &e) != nil {
			return nil, ErrInvalid
		}
		if err = s.accept(e, false); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Source) get(ctx context.Context, l *netload.Loader, name string, limit int) ([]byte, error) {
	if !s.local {
		return l.CatalogData(ctx, s.base+name, limit)
	}
	f, err := os.OpenInRoot(s.base, name)
	if err != nil {
		return nil, err
	}
	return read(f, limit)
}

func (s *Source) Refresh(ctx context.Context, l *netload.Loader) error {
	data, err := s.get(ctx, l, "catalog.json", netload.ReleaseLimit)
	if err != nil {
		return err
	}
	sig, err := s.get(ctx, l, "catalog.json.sig", netload.ReleaseLimit)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return s.accept(envelope{data, sig}, true)
}

func (s *Source) accept(e envelope, refresh bool) error {
	var c Catalog
	if !updates.VerifyCatalog(s.rsa, s.ml, e.Data, e.Signature) || !updates.DecodeMetadata(e.Data, &c) || !c.Valid() {
		return ErrInvalid
	}
	digest := updates.Digest(e.Data)
	s.mu.Lock()
	defer s.mu.Unlock()
	if refresh {
		if !c.fresh() {
			return ErrInvalid
		}
		if old := s.current; old != nil && (c.Sequence < old.Sequence || c.Sequence == old.Sequence && digest != s.digest) {
			return ErrInvalid
		}
		if s.cache != "" {
			data, err := json.Marshal(e)
			if err != nil {
				return err
			}
			tmp, err := os.CreateTemp(filepath.Dir(s.cache), ".catalog-*")
			if err != nil {
				return err
			}
			defer os.Remove(tmp.Name())
			_, err = tmp.Write(data)
			if err == nil {
				err = tmp.Sync()
			}
			if err = errors.Join(err, tmp.Close()); err != nil {
				return err
			}
			if err = os.Rename(tmp.Name(), s.cache); err != nil {
				return err
			}
		}
	}
	s.current, s.digest = &c, digest
	return nil
}

func (c *Catalog) fresh() bool {
	now := time.Now()
	return c != nil && !c.Issued.After(now.Add(5*time.Minute)) && now.Before(c.Expires)
}

// Current returns the immutable verified snapshot, if still fresh.
func (s *Source) Current() *Catalog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.current.fresh() {
		return s.current
	}
	return nil
}

func (s *Source) Lookup(digest string) (Entry, bool) {
	if c := s.Current(); c != nil {
		for _, a := range c.Apps {
			if a.Digest == digest {
				return a, true
			}
		}
	}
	return Entry{}, false
}

// Package checks the entire archive and the app's own signed release.
func (s *Source) Package(ctx context.Context, l *netload.Loader, digest string) (*widgets.Package, error) {
	a, ok := s.Lookup(digest)
	if !ok {
		return nil, ErrInvalid
	}
	data, err := s.get(ctx, l, a.Digest+".ombrine", a.Size)
	if err != nil {
		return nil, err
	}
	if len(data) != a.Size || updates.Digest(data) != a.Digest {
		return nil, ErrInvalid
	}
	pkg, err := widgets.ReadPackage(data)
	kind := widgets.Kind(a.Kind)
	if kind == "" {
		kind = widgets.Offline
	}
	if err != nil || pkg.Name() != a.Name || pkg.SigningID() != a.SigningID || pkg.Release() != a.Release || pkg.Kind() != kind || !slices.Equal(pkg.Servers(), a.Servers) {
		return nil, ErrInvalid
	}
	return pkg, nil
}

// OpenBundle is for offline apps shipped with the browser. The host opts
// in explicitly. Neither a regular local catalogue nor a remote publisher
// can enable first-use installation through catalogue metadata.
func OpenBundle(path, profileDir string) (*Source, error) {
	s, err := Open(path, profileDir)
	if err != nil {
		return nil, err
	}
	if !s.local {
		return nil, ErrInvalid
	}
	if err = s.Refresh(context.Background(), nil); err != nil {
		return nil, err
	}
	s.bundled = true
	return s, nil
}

func (s *Source) Bundled() bool { return s.bundled }
