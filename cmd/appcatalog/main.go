// Command appcatalog builds a static catalogue from reviewed signed app packages.
package main

import (
	"crypto"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha512"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"browser/internal/appcatalog"
	"browser/internal/updates"
	"browser/internal/widgetid"
	"browser/netload"
	"browser/profile/widgets"
)

type privateKeys struct{ RSA, ML []byte }
type listing struct{ Slug, Publisher, Description, Category, Icon string }

func main() {
	key := flag.String("key", "", "private signing file outside the public directory")
	initKeys := flag.Bool("init", false, "create new signing keys without overwriting an existing file")
	in := flag.String("in", "", "reviewed directory with listings.json and <slug>.ombrine")
	out := flag.String("out", "", "new public directory")
	base := flag.String("base", ".", "HTTPS base URL or . for a local catalogue")
	seq := flag.Uint64("sequence", 0, "increasing publication number")
	flag.Parse()
	if err := run(*key, *initKeys, *in, *out, *base, *seq); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(key string, initKeys bool, in, out, base string, seq uint64) error {
	if key == "" {
		return errors.New("provide -key")
	}
	if initKeys {
		r, err := rsa.GenerateKey(rand.Reader, 4096)
		if err != nil {
			return err
		}
		m, err := mldsa.GenerateKey(mldsa.MLDSA87())
		if err != nil {
			return err
		}
		raw, err := json.Marshal(privateKeys{x509.MarshalPKCS1PrivateKey(r), m.Bytes()})
		if err != nil {
			return err
		}
		f, err := os.OpenFile(key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(raw)
		return errors.Join(err, f.Close())
	}
	if in == "" || out == "" || seq == 0 {
		return errors.New("provide -in, -out and a positive -sequence")
	}
	raw, err := os.ReadFile(key)
	if err != nil {
		return err
	}
	var k privateKeys
	if !updates.DecodeMetadata(raw, &k) {
		return appcatalog.ErrInvalid
	}
	r, err := x509.ParsePKCS1PrivateKey(k.RSA)
	if err != nil {
		return err
	}
	m, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), k.ML)
	if err != nil {
		return err
	}
	list, err := os.ReadFile(filepath.Join(in, "listings.json"))
	if err != nil {
		return err
	}
	var apps []listing
	if !updates.DecodeMetadata(list, &apps) || len(apps) > 120 {
		return appcatalog.ErrInvalid
	}
	if _, err = os.Lstat(out); !os.IsNotExist(err) {
		return errors.New("output must be a new directory")
	}
	stage, err := os.MkdirTemp(filepath.Dir(out), ".appcatalog-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	write := func(name string, b []byte) error { return os.WriteFile(filepath.Join(stage, name), b, 0644) }
	now := time.Now().UTC().Truncate(time.Second)
	c := appcatalog.Catalog{Schema: 1, Sequence: seq, Issued: now, Expires: now.Add(90 * 24 * time.Hour), Apps: []appcatalog.Entry{}}
	for _, a := range apps {
		if !widgetid.ValidShortName(a.Slug) {
			return appcatalog.ErrInvalid
		}
		f, err := os.OpenInRoot(in, a.Slug+".ombrine")
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(f, widgets.MaxPackageBytes+1))
		f.Close()
		if err != nil {
			return err
		}
		pkg, err := widgets.ReadPackage(b)
		if err != nil || pkg.Release() == 0 {
			return fmt.Errorf("%s requires a valid signed package", a.Slug)
		}
		digest := updates.Digest(b)
		c.Apps = append(c.Apps, appcatalog.Entry{Slug: a.Slug, Category: a.Category, Icon: a.Icon, Publisher: a.Publisher, Description: a.Description, Name: pkg.Name(), SigningID: pkg.SigningID(), Release: pkg.Release(), Digest: digest, Size: len(b)})
		if err = write(digest+".ombrine", b); err != nil {
			return err
		}
	}
	data, err := json.Marshal(c)
	if err != nil || !c.Valid() || len(data) > netload.ReleaseLimit {
		return appcatalog.ErrInvalid
	}
	msg := append([]byte(updates.CatalogDomain), data...)
	h := sha512.Sum384(msg)
	rs, err := rsa.SignPSS(rand.Reader, r, crypto.SHA384, h[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	if err != nil {
		return err
	}
	ms, err := m.Sign(rand.Reader, msg, nil)
	if err != nil {
		return err
	}
	sig, err := json.Marshal(updates.Envelope{Signatures: []updates.Signature{{Algorithm: updates.RSA, Value: rs}, {Algorithm: updates.ML, Value: ms}}})
	if err != nil || !updates.VerifyCatalog(&r.PublicKey, m.PublicKey(), data, sig) {
		return appcatalog.ErrInvalid
	}
	trust, err := json.Marshal(appcatalog.Trust{Base: base, RSA: x509.MarshalPKCS1PublicKey(&r.PublicKey), ML: m.PublicKey().Bytes()})
	if err != nil {
		return err
	}
	for name, b := range map[string][]byte{"catalog.json": data, "catalog.json.sig": sig, "trust.json": trust} {
		if err = write(name, b); err != nil {
			return err
		}
	}
	if _, err = appcatalog.Open(filepath.Join(stage, "trust.json"), ""); err != nil {
		return err
	}
	return os.Rename(stage, out)
}
