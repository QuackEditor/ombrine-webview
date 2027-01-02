package appcatalog

import (
	"crypto/x509"
	"testing"

	"browser/internal/updates"
)

func TestOpenOfficial(t *testing.T) {
	s, err := OpenOfficial(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.base != OfficialBase || s.local || s.Bundled() || s.ml != nil {
		t.Fatalf("official source: base %q local %v bundled %v", s.base, s.local, s.Bundled())
	}
	k, err := updates.ReleaseKey()
	if err != nil || !k.Equal(s.rsa) {
		t.Fatal("official catalogue key is not the pinned release key")
	}
	if s.Current() != nil {
		t.Fatal("official catalogue loaded before any refresh")
	}
}

func TestBuiltInTrustNeedsHTTPS(t *testing.T) {
	k, _ := updates.ReleaseKey()
	if _, err := open(Trust{Base: ".", RSA: x509.MarshalPKCS1PublicKey(k)}, "", ""); err == nil {
		t.Fatal("built-in trust accepted a local base")
	}
}
