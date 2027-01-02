package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"hash/crc32"
	"io"
	"math/rand"
	"testing"
)

func testZip(t testing.TB, seed int64) []byte {
	r := rand.New(rand.NewSource(seed))
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := []string{"AndroidManifest.xml", "classes.dex", "lib/arm64-v8a/libombrine.so", "res/a.png", "assets/f.ttf", "lib/x86_64/libombrine.so"}
	for i, n := range names {
		data := make([]byte, r.Intn(9000))
		r.Read(data)
		method := zip.Store
		if i%2 == 1 {
			method = zip.Deflate
		}
		// Sizes up front, as zip and aapt2 write them: no data descriptor.
		raw := data
		if method == zip.Deflate {
			var c bytes.Buffer
			fw, _ := flate.NewWriter(&c, flate.DefaultCompression)
			fw.Write(data)
			fw.Close()
			raw = c.Bytes()
		}
		h := &zip.FileHeader{Name: n, Method: method, CRC32: crc(data),
			CompressedSize64: uint64(len(raw)), UncompressedSize64: uint64(len(data))}
		fw, err := w.CreateRaw(h)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(raw)
	}
	// An empty directory entry: stored, never padded.
	if _, err := w.CreateRaw(&zip.FileHeader{Name: "assets/", Method: zip.Store}); err != nil {
		t.Fatal(err)
	}
	w.SetComment("c")
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAlign(t *testing.T) {
	for seed := int64(0); seed < 20; seed++ {
		in := testZip(t, seed)
		out, err := align(in, 4, true)
		if err != nil {
			t.Fatal(err)
		}
		zin, _ := zip.NewReader(bytes.NewReader(in), int64(len(in)))
		zout, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
		if err != nil {
			t.Fatal(err)
		}
		if len(zin.File) != len(zout.File) || zout.Comment != "" {
			t.Fatalf("seed %d: entries or comment changed", seed)
		}
		for i, f := range zout.File {
			if f.Name != zin.File[i].Name {
				t.Fatalf("seed %d: order changed", seed)
			}
			a, b := read(t, zin.File[i]), read(t, f)
			if !bytes.Equal(a, b) {
				t.Fatalf("seed %d: %s content changed", seed, f.Name)
			}
			if f.Method == zip.Store && f.Name != "assets/" {
				off, err := f.DataOffset()
				if err != nil {
					t.Fatal(err)
				}
				want := int64(4)
				if len(f.Name) > 3 && f.Name[len(f.Name)-3:] == ".so" {
					want = soPage
				}
				if off%want != 0 {
					t.Errorf("seed %d: %s at %d, not aligned to %d", seed, f.Name, off, want)
				}
			}
		}
		// Aligning again changes nothing.
		again, err := align(out, 4, true)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("seed %d: realigning changed the file (%v)", seed, err)
		}
	}
}

func TestAlignRejectsBadInput(t *testing.T) {
	in := testZip(t, 1)
	// Data descriptors (Go's zip writer adds them) are refused, never
	// aligned differently from the SDK tool.
	var dd bytes.Buffer
	w := zip.NewWriter(&dd)
	fw, _ := w.Create("x")
	fw.Write([]byte("hello"))
	w.Close()
	if _, err := align(dd.Bytes(), 4, true); err == nil {
		t.Error("accepted a data descriptor")
	}
	for _, bad := range [][]byte{nil, []byte("PK"), in[:len(in)/2], append(append([]byte{}, in...), 0)} {
		if _, err := align(bad, 4, true); err == nil {
			t.Errorf("accepted a %d-byte bad input", len(bad))
		}
	}
}

func FuzzAlign(f *testing.F) {
	f.Add(testZip(f, 2))
	f.Fuzz(func(t *testing.T, b []byte) {
		align(b, 4, true) // must not panic
	})
}

func read(t *testing.T, f *zip.File) []byte {
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func crc(b []byte) uint32 { return crc32.ChecksumIEEE(b) }
