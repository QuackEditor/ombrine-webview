package widgets

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"testing"
)

// Format 3 packages are signed with P-384 deterministically: the same
// content, key and release give the same bytes, a changed file breaks the
// signature, and format 2 (Ed25519) packages are refused.
func TestSignedPackageP384(t *testing.T) {
	key, err := newSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"index.html": []byte("<p>hi"), "js/a.js": []byte("1")}
	var a, b bytes.Buffer
	if err := BuildPackage("Tide", nil, files, key, 3, &a); err != nil {
		t.Fatal(err)
	}
	if err := BuildPackage("Tide", nil, files, key, 3, &b); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("packing is not reproducible")
	}
	p, err := ReadPackage(a.Bytes())
	if err != nil || p.Release() != 3 || p.header.Version != 3 {
		t.Fatal("format 3 package refused", err)
	}
	// a changed file under the same signature
	h := p.header
	if raw := repackRaw(t, h, map[string][]byte{"index.html": []byte("<p>bye"), "js/a.js": []byte("1")}); raw != nil {
		if _, err := ReadPackage(raw); err == nil {
			t.Fatal("changed file accepted")
		}
	}
	// a format 2 package, validly signed with Ed25519
	_, priv, _ := ed25519.GenerateKey(nil)
	old := packageHeader{Version: 2, Kind: Offline, Name: "Tide"}
	old.Release = 1
	old.PublicKey = priv.Public().(ed25519.PublicKey)
	data, _ := json.Marshal(struct {
		Header packageHeader
		Files  map[string][32]byte
	}{old, nil})
	old.Signature = ed25519.Sign(priv, data)
	if _, err := ReadPackage(repackRaw(t, old, files)); err == nil {
		t.Fatal("format 2 (Ed25519) package accepted")
	}
}

func TestOnlinePackageRoundTrip(t *testing.T) {
	key, err := newSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"index.html":  []byte("<p>rates"),
		"widget.json": []byte(`{"kind":"online","servers":["https://api.frankfurter.dev"]}`),
	}
	var buf bytes.Buffer
	if err := BuildRelease(Online, []string{"https://api.frankfurter.dev"}, "Rates", nil, files, key, 1, &buf); err != nil {
		t.Fatal(err)
	}
	p, err := ReadPackage(buf.Bytes())
	if err != nil || p.Kind() != Online || len(p.Servers()) != 1 || p.Servers()[0] != "https://api.frankfurter.dev" {
		t.Fatal("online package", err, p)
	}
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w, err := s.InstallPackage(p)
	if err != nil || w.Kind != Online || len(w.Servers) != 1 {
		t.Fatal("install online", err, w)
	}
	for _, server := range []string{"https://other.example", "https://api.frankfurter.dev"} {
		buf.Reset()
		if err := BuildRelease(Online, []string{server}, "Rates", nil, map[string][]byte{"index.html": []byte("<p>rates 2")}, key, 2, &buf); err != nil {
			t.Fatal(err)
		}
		next, err := ReadPackage(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		updates := s.PackageUpdates(next)
		if server != w.Servers[0] {
			if len(updates) != 0 {
				t.Fatal("offered an update with a different server")
			}
		} else if len(updates) != 1 || updates[0].ID != w.ID {
			t.Fatal("missing compatible update")
		}
	}
	if err := BuildRelease(Offline, []string{"https://api.frankfurter.dev"}, "Rates", nil, files, key, 1, &bytes.Buffer{}); err == nil {
		t.Fatal("offline package with servers")
	}
}

func repackRaw(t *testing.T, h packageHeader, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	meta, _ := json.Marshal(h)
	w, _ := z.Create("ombrine.json")
	w.Write(meta)
	for p, d := range files {
		w, _ := z.Create("files/" + p)
		w.Write(d)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
