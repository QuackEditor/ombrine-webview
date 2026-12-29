//go:build darwin && !ios && !nogpu

package helper

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfile(t *testing.T) {
	p := Profile(&Policy{ReadOnly: []string{"/Library/Video", "relative", "/bad\"quote"}}, "(allow mach-lookup (global-name \"x\"))")
	if !strings.HasPrefix(p, "(version 1)\n(deny default)\n") {
		t.Fatalf("profile does not start with deny default:\n%s", p)
	}
	if !strings.Contains(p, `(subpath "/Library/Video")`) || strings.Contains(p, "relative") || strings.Contains(p, "bad") {
		t.Fatalf("ReadOnly rules:\n%s", p)
	}
	if !strings.HasSuffix(p, "(allow mach-lookup (global-name \"x\"))\n") {
		t.Fatalf("extra rules:\n%s", p)
	}
	for _, bad := range []string{"network", "file-write*", "process-fork", "process-exec", "user-preference"} {
		if strings.Contains(BaseProfile, bad) {
			t.Errorf("BaseProfile mentions %s", bad)
		}
	}
}

func TestReadFramed(t *testing.T) {
	msg, err := encodeReady(map[string]any{"x": 1}, Ready{PID: 7, Sandbox: "seatbelt"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := readFramed(bytes.NewReader(frame(msg)))
	if err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("round trip: %v", err)
	}
	for _, n := range []uint32{0, 3, MaxReady + 1, 1 << 31} {
		b := binary.LittleEndian.AppendUint32(nil, n)
		if _, err := readFramed(bytes.NewReader(append(b, make([]byte, 16)...))); err == nil {
			t.Errorf("length %d accepted", n)
		}
	}
	if _, err := readFramed(bytes.NewReader(frame(msg)[:10])); err == nil {
		t.Error("short message accepted")
	}
}

// The profile lets a role stat the parents of its read-only paths (to
// resolve them), and nothing more of them.
func TestProfileAncestors(t *testing.T) {
	prof := Profile(&Policy{ReadOnly: []string{"/System/Library/Fonts", "/Library/Fonts"}})
	for _, want := range []string{
		`(allow file-read* (subpath "/System/Library/Fonts") (subpath "/Library/Fonts"))`,
		`(allow file-read-metadata (literal "/System/Library") (literal "/System") (literal "/") (literal "/Library"))`,
	} {
		if !strings.Contains(prof, want) {
			t.Fatalf("profile lacks %s:\n%s", want, prof)
		}
	}
}

// Read-only paths that are all refused never become a bare read rule.
func TestProfileNoBareRead(t *testing.T) {
	prof := Profile(&Policy{ReadOnly: []string{"relative", "/bad\"quote"}})
	if strings.Contains(prof, "(allow file-read*)") || strings.Contains(prof, "file-read-metadata") {
		t.Fatalf("profile:\n%s", prof)
	}
}

// A read-only directory behind a symbolic link (the test's temporary
// directory: /var is /private/var) is allowed by its real path too, the
// one Seatbelt matches.
func TestProfileResolvesLinks(t *testing.T) {
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	prof := Profile(&Policy{ReadOnly: []string{dir}})
	if !strings.Contains(prof, `(subpath "`+dir+`")`) || !strings.Contains(prof, `(subpath "`+real+`")`) {
		t.Fatalf("profile for %s (real %s):\n%s", dir, real, prof)
	}
}
