package main

import (
	"browser/netload"
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"browser/internal/appcatalog"
	"browser/profile/widgets"
)

// signPartial does what scripts/release.sh sign-catalog does with
// openssl: an RSA-PSS SHA-384 signature with a 48-byte salt of
// OUT.sign/message, and the keystore certificate in cert.pem (with
// bag attributes, as openssl pkcs12 prints them).
func signPartial(t *testing.T, key *rsa.PrivateKey, out string) {
	t.Helper()
	stage := signDir(out)
	msg, err := os.ReadFile(filepath.Join(stage, messageFile))
	if err != nil {
		t.Fatal(err)
	}
	h := sha512.Sum384(msg)
	sig, err := rsa.SignPSS(rand.Reader, key, crypto.SHA384, h[:], &rsa.PSSOptions{SaltLength: 48})
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Ombrine"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	var cert bytes.Buffer
	cert.WriteString("Bag Attributes\n    friendlyName: ombrine\n")
	if err = pem.Encode(&cert, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stage, sigFile), sig, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stage, certFile), cert.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogRoundTrip(t *testing.T) {
	dir := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key, err := rsa.GenerateKey(rand.Reader, 4096)
	check(err)
	other, err := rsa.GenerateKey(rand.Reader, 4096)
	check(err)
	s := widgets.OpenMemory()
	defer s.Close()
	w, err := s.Create("Puzzle", widgets.Offline, nil, widgets.Made)
	check(err)
	_, err = s.Apply(w.ID, widgets.Change{Write: map[string][]byte{"index.html": []byte("example")}})
	check(err)
	f, err := os.Create(filepath.Join(dir, "puzzle.ombrine"))
	check(err)
	check(s.WritePackage(w.ID, f))
	check(f.Close())
	check(os.WriteFile(filepath.Join(dir, "listings.json"), []byte(`[{"slug":"puzzle","category":"games","publisher":"Studio","description":"An offline puzzle."}]`), 0600))
	ctx := context.Background()
	open := func(folder string) *appcatalog.Source {
		t.Helper()
		path := filepath.Join(dir, folder, "trust.json")
		src, err := appcatalog.Open(path, dir)
		check(err)
		return src
	}
	publish := func(folder string, n uint64) {
		t.Helper()
		out := filepath.Join(dir, folder)
		check(build(dir, out, ".", n))
		signPartial(t, key, out)
		check(finish(out))
	}
	// A signature by another key, or a changed catalogue, never finishes.
	bad := filepath.Join(dir, "bad")
	check(build(dir, bad, ".", 2))
	signPartial(t, other, bad)
	check(os.WriteFile(filepath.Join(signDir(bad), certFile), mustCert(t, key), 0600))
	if finish(bad) == nil {
		t.Fatal("finished with a signature by another key")
	}
	if build(dir, filepath.Join(dir, "web"), "http://example.org/", 2) == nil {
		t.Fatal("accepted a non-https base")
	}
	publish("new", 2)
	if _, err := os.Stat(filepath.Join(dir, "new", messageFile)); !os.IsNotExist(err) {
		t.Fatal("published the signing message")
	}
	trustRaw, err := os.ReadFile(filepath.Join(dir, "new", "trust.json"))
	check(err)
	if bytes.Contains(trustRaw, []byte(`"ml"`)) {
		t.Fatalf("trust.json pins an ML-DSA key: %s", trustRaw)
	}
	bundle, err := appcatalog.OpenBundle(filepath.Join(dir, "new", "trust.json"), "")
	check(err)
	if !bundle.Bundled() || bundle.Current() == nil || len(bundle.Current().Apps) != 1 {
		t.Fatal("bundled catalogue was not ready at launch")
	}
	source := open("new")
	if source.Bundled() || source.Current() != nil {
		t.Fatal("unrequested refresh")
	}
	check(source.Refresh(ctx, nil))
	a := source.Current().Apps[0]
	if a.Category != "games" {
		t.Fatal(a)
	}
	pkg, err := source.Package(ctx, nil, a.Digest)
	check(err)
	if pkg.Name() != w.Name || pkg.Release() != 1 {
		t.Fatal(a)
	}
	// Serve the same static files through an isolated TLS transport.
	server := httptest.NewTLSServer(http.FileServer(http.Dir(filepath.Join(dir, "new"))))
	defer server.Close()
	raw, err := os.ReadFile(filepath.Join(dir, "new", "trust.json"))
	check(err)
	var trust appcatalog.Trust
	check(json.Unmarshal(raw, &trust))
	trust.Base = server.URL
	raw, err = json.Marshal(trust)
	check(err)
	check(os.WriteFile(filepath.Join(dir, "https.json"), raw, 0600))
	if _, err := appcatalog.OpenBundle(filepath.Join(dir, "https.json"), ""); err == nil {
		t.Fatal("remote catalogue accepted as bundled")
	}
	remote, err := appcatalog.Open(filepath.Join(dir, "https.json"), "")
	check(err)
	loader := netload.NewLoader()
	loader.Client = server.Client()
	check(remote.Refresh(ctx, loader))
	_, err = remote.Package(ctx, loader, a.Digest)
	check(err)
	check(os.WriteFile(filepath.Join(dir, "new", a.Digest+".ombrine"), []byte("changed"), 0600))
	if _, err = source.Package(ctx, nil, a.Digest); err == nil {
		t.Fatal("changed package accepted")
	}
	publish("old", 1)
	old := open("old")
	if old.Current().Sequence != 2 || old.Refresh(ctx, nil) == nil {
		t.Fatal("cached sequence rolled back")
	}
	check(os.WriteFile(filepath.Join(dir, "new", "catalog.json.sig"), []byte("{}"), 0600))
	if source.Refresh(ctx, nil) == nil || source.Current().Sequence != 2 {
		t.Fatal("lost known good cache")
	}
}

func mustCert(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Ombrine"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func mustKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 4096)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
