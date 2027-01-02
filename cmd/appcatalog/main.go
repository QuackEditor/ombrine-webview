// Command appcatalog builds a static catalogue from reviewed signed app
// packages. "appcatalog pack" first builds those packages from app
// sources, signing each with a key derived from the library's app seed
// ("appcatalog seed" makes one; see pack.go). The catalogue is signed
// with the release key, the RSA-4096 key of the Android release PKCS#12
// keystore, by scripts/release.sh sign-catalog, which runs (after pack,
// when given -apps):
//
//	appcatalog build -in REVIEWED -out OUT -base BASE -sequence N
//	openssl: OUT.sign/message -> OUT.sign/rsa.sig, and the keystore's
//	         certificate -> OUT.sign/cert.pem
//	appcatalog finish -out OUT
//
// build writes the packages and catalog.json into OUT.partial, and the
// exact bytes to sign into OUT.sign; finish verifies the signature
// against the certificate's key, writes catalog.json.sig and trust.json,
// and renames OUT.partial to OUT. The private key never reaches this
// program, and nothing is deleted: OUT.sign (public data only) and a
// failed OUT.partial stay for inspection.
package main

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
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

type listing struct{ Slug, Publisher, Description, Category, Icon string }

// Files of OUT.sign: written by build and release.sh, read by finish.
const (
	messageFile = "message"
	sigFile     = "rsa.sig"
	certFile    = "cert.pem"
	baseFile    = "base"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	fs := flag.NewFlagSet("appcatalog "+os.Args[1], flag.ExitOnError)
	in := fs.String("in", "", "reviewed directory with listings.json and <slug>.ombrine")
	out := fs.String("out", "", "new public directory")
	base := fs.String("base", ".", "HTTPS base URL or . for a local catalogue")
	seq := fs.Uint64("sequence", 0, "increasing publication number")
	apps := fs.String("apps", "", "pack: directory of apps/<slug> sources")
	seed := fs.String("seed", "", "pack: the 32-byte app signing seed file")
	prev := fs.String("prev", "", "pack: the last published catalog.json, to check release numbers")
	_ = fs.Parse(os.Args[2:])
	var err error
	switch os.Args[1] {
	case "seed":
		err = newSeed(*out)
	case "pack":
		err = pack(*apps, *seed, *out, *prev)
	case "build":
		err = build(*in, *out, *base, *seq)
	case "finish":
		err = finish(*out)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "appcatalog:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: appcatalog seed -out FILE\n       appcatalog pack -apps DIR -seed FILE -out DIR [-prev catalog.json]\n       appcatalog build -in DIR -out DIR [-base URL] -sequence N\n       appcatalog finish -out DIR\n(pack, build and finish are normally run by scripts/release.sh sign-catalog)")
	os.Exit(2)
}

func partial(out string) string { return filepath.Clean(out) + ".partial" }
func signDir(out string) string { return filepath.Clean(out) + ".sign" }

// build writes OUT.partial (the packages and catalog.json) and OUT.sign
// (base, and message: the catalogue domain followed by catalog.json, the
// bytes to sign).
func build(in, out, base string, seq uint64) error {
	if in == "" || out == "" || seq == 0 {
		return errors.New("provide -in, -out and a positive -sequence")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return errors.New("output must be a new directory")
	}
	if !appcatalog.ValidBase(base) {
		return fmt.Errorf("invalid -base %q: use . or an https URL", base)
	}
	stage, sd := partial(out), signDir(out)
	for _, d := range []string{stage, sd} {
		if err := os.Mkdir(d, 0755); err != nil {
			return fmt.Errorf("%w (use a new -out)", err)
		}
	}
	write := func(name string, b []byte) error { return os.WriteFile(filepath.Join(stage, name), b, 0644) }
	list, err := os.ReadFile(filepath.Join(in, "listings.json"))
	if err != nil {
		return err
	}
	var apps []listing
	if !updates.DecodeMetadata(list, &apps) || len(apps) > 120 {
		return appcatalog.ErrInvalid
	}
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
		kind := string(pkg.Kind())
		if pkg.Kind() == widgets.Offline {
			kind = ""
		}
		c.Apps = append(c.Apps, appcatalog.Entry{Slug: a.Slug, Category: a.Category, Icon: a.Icon, Publisher: a.Publisher, Description: a.Description, Name: pkg.Name(), SigningID: pkg.SigningID(), Release: pkg.Release(), Digest: digest, Size: len(b), Kind: kind, Servers: pkg.Servers()})
		if err = write(digest+".ombrine", b); err != nil {
			return err
		}
	}
	data, err := json.Marshal(c)
	if err != nil || !c.Valid() || len(data) > netload.ReleaseLimit {
		return appcatalog.ErrInvalid
	}
	if err = write("catalog.json", data); err != nil {
		return err
	}
	for name, b := range map[string][]byte{baseFile: []byte(base), messageFile: append([]byte(updates.CatalogDomain), data...)} {
		if err = os.WriteFile(filepath.Join(sd, name), b, 0644); err != nil {
			return err
		}
	}
	return nil
}

// finish turns OUT.partial into the published directory OUT, using the
// signature and certificate release.sh added to OUT.sign.
func finish(out string) error {
	if out == "" {
		return errors.New("provide -out")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return errors.New("output must be a new directory")
	}
	stage, sd := partial(out), signDir(out)
	read := func(dir, name string, limit int64) ([]byte, error) {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err == nil && int64(len(b)) > limit {
			err = fmt.Errorf("%s is too large", name)
		}
		return b, err
	}
	data, err := read(stage, "catalog.json", netload.ReleaseLimit)
	if err != nil {
		return err
	}
	base, err := read(sd, baseFile, 4096)
	if err != nil {
		return err
	}
	rs, err := read(sd, sigFile, 1024)
	if err != nil {
		return err
	}
	certPEM, err := read(sd, certFile, 64<<10)
	if err != nil {
		return err
	}
	key, err := certKey(certPEM)
	if err != nil {
		return err
	}
	sig, err := json.Marshal(updates.Envelope{Signatures: []updates.Signature{{Algorithm: updates.RSA, Value: rs}}})
	if err != nil || !updates.VerifyCatalog(key, nil, data, sig) {
		return errors.New("the signature does not verify with the keystore certificate's key")
	}
	trust, err := json.Marshal(appcatalog.Trust{Base: string(base), RSA: x509.MarshalPKCS1PublicKey(key)})
	if err != nil {
		return err
	}
	for name, b := range map[string][]byte{"catalog.json.sig": sig, "trust.json": trust} {
		if err = os.WriteFile(filepath.Join(stage, name), b, 0644); err != nil {
			return err
		}
	}
	if _, err = appcatalog.Open(filepath.Join(stage, "trust.json"), ""); err != nil {
		return err
	}
	return os.Rename(stage, out)
}

// certKey returns the RSA-4096 public key of the first certificate in
// PEM text (openssl pkcs12 -nokeys output, bag attributes allowed).
func certKey(text []byte) (*rsa.PublicKey, error) {
	for {
		var b *pem.Block
		b, text = pem.Decode(text)
		if b == nil {
			return nil, errors.New("no certificate in cert.pem")
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, err
		}
		k, ok := c.PublicKey.(*rsa.PublicKey)
		if !ok || k.N.BitLen() != 4096 {
			return nil, errors.New("the keystore key is not RSA-4096")
		}
		return k, nil
	}
}
