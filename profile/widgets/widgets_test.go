package widgets

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"browser/internal/widgetid"
)

func mustApply(t *testing.T, s *Store, id widgetid.ID, c Change) int {
	t.Helper()
	n, err := s.Apply(id, c)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return n
}

func read(t *testing.T, s *Store, id widgetid.ID, p string) string {
	t.Helper()
	b, err := s.ReadFile(id, p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func TestCreateApplyReopen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Create("  Notes\u202e\x07 ", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "Notes" || !w.ID.Valid() || w.ID.Library() || w.Kind != Offline {
		t.Fatalf("created %+v", w)
	}
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"index.html": []byte("<p>hi"), "js/app.js": []byte("1")}, Author: "assistant", Note: "First version"})
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"js/app.js": []byte("2")}, Author: "assistant"})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, ok := s.Get(w.ID)
	if !ok || got.Name != "Notes" {
		t.Fatalf("reopened %+v %v", got, ok)
	}
	if read(t, s, w.ID, "js/app.js") != "2" || read(t, s, w.ID, "index.html") != "<p>hi" {
		t.Fatal("contents after reopen")
	}
	files, _ := s.Files(w.ID)
	if len(files) != 2 || files[0].Path != "index.html" || files[1].Path != "js/app.js" {
		t.Fatalf("files %+v", files)
	}
	h, _ := s.History(w.ID)
	if len(h) != 2 || h[0].Rev != 2 || h[1].Note != "First version" || h[1].Author != "assistant" {
		t.Fatalf("history %+v", h)
	}
}

func TestUndo(t *testing.T) {
	s := OpenMemory()
	w, _ := s.Create("Game", Offline, nil, Made)
	if _, err := s.Undo(w.ID); !errors.Is(err, ErrNothingUndo) {
		t.Fatalf("undo of nothing: %v", err)
	}
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"a": []byte("1")}})
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"a": []byte("2")}})
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"a": []byte("3")}})
	for _, want := range []string{"2", "1"} {
		if _, err := s.Undo(w.ID); err != nil {
			t.Fatal(err)
		}
		if read(t, s, w.ID, "a") != want {
			t.Fatalf("after undo want %s", want)
		}
	}
	// a change after an undo drops the undone revisions
	n := mustApply(t, s, w.ID, Change{Write: map[string][]byte{"a": []byte("4")}})
	if n <= 3 {
		t.Fatalf("revision number %d reused", n)
	}
	h, _ := s.History(w.ID)
	if len(h) != 2 {
		t.Fatalf("history after undo and change: %+v", h)
	}
	s.Undo(w.ID)
	if read(t, s, w.ID, "a") != "1" {
		t.Fatal("undo after the new change")
	}
	if _, err := s.Undo(w.ID); !errors.Is(err, ErrNothingUndo) || read(t, s, w.ID, "a") != "1" {
		t.Fatalf("undo past installation: %v", err)
	}
}

func TestUndoDepthAndPruning(t *testing.T) {
	s := OpenMemory()
	w, _ := s.Create("Clock", Offline, nil, Made)
	for i := range MaxUndo + 10 {
		mustApply(t, s, w.ID, Change{Write: map[string][]byte{"a": []byte(fmt.Sprint(i))}})
	}
	h, _ := s.History(w.ID)
	if len(h) != MaxUndo+1 {
		t.Fatalf("kept %d revisions, want %d", len(h), MaxUndo+1)
	}
	undone := 0
	for {
		if _, err := s.Undo(w.ID); err != nil {
			break
		}
		undone++
	}
	if undone != MaxUndo {
		t.Fatalf("undid %d times, want %d", undone, MaxUndo)
	}
	// only bodies of kept revisions remain
	k := s.kvs[w.ID]
	bodies := 0
	k.Ascend([]byte("b/"), []byte("b0"), func([]byte) bool { bodies++; return true })
	if bodies != MaxUndo+1 {
		t.Fatalf("%d bodies kept", bodies)
	}
}

func TestHistoryBytesBound(t *testing.T) {
	s := OpenMemory()
	w, _ := s.Create("Big", Offline, nil, Made)
	big := bytes.Repeat([]byte("x"), MaxFileBytes)
	for i := range 8 {
		b := append([]byte(nil), big...)
		b[0] = byte('a' + i)
		mustApply(t, s, w.ID, Change{Write: map[string][]byte{"big.bin": b}})
	}
	h, _ := s.History(w.ID)
	var total int64
	for _, r := range h {
		total += r.Bytes
	}
	if total > maxHistoryBytes {
		t.Fatalf("history keeps %d bytes", total)
	}
	if read(t, s, w.ID, "big.bin")[0] != 'a'+7 {
		t.Fatal("current file lost")
	}
}

func TestLimits(t *testing.T) {
	s := OpenMemory()
	w, _ := s.Create("Lim", Offline, nil, Made)
	bad := []Change{
		{Write: map[string][]byte{"../x": nil}},
		{Write: map[string][]byte{"/abs": nil}},
		{Write: map[string][]byte{"a//b": nil}},
		{Write: map[string][]byte{"a/./b": nil}},
		{Write: map[string][]byte{"sp ace": nil}},
		{Write: map[string][]byte{"é": nil}},
		{Write: map[string][]byte{"a\\b": nil}},
		{Write: map[string][]byte{"a/": nil}},
		{Write: map[string][]byte{strings.Repeat("a", MaxPathBytes+1): nil}},
		{Write: map[string][]byte{"big": make([]byte, MaxFileBytes+1)}},
		{Delete: []string{"missing"}},
		{},
	}
	for i, c := range bad {
		if _, err := s.Apply(w.ID, c); err == nil {
			t.Errorf("change %d accepted", i)
		}
	}
	// total size
	c := Change{Write: map[string][]byte{}}
	for i := range 3 {
		c.Write[fmt.Sprintf("f%d", i)] = make([]byte, MaxFileBytes)
	}
	if _, err := s.Apply(w.ID, c); !errors.Is(err, ErrLimit) {
		t.Fatalf("30 MiB accepted: %v", err)
	}
	// file count
	c = Change{Write: map[string][]byte{}}
	for i := range MaxFiles + 1 {
		c.Write[fmt.Sprintf("f%d", i)] = []byte{1}
	}
	if _, err := s.Apply(w.ID, c); !errors.Is(err, ErrLimit) {
		t.Fatalf("too many files accepted: %v", err)
	}
	// a path that is both a file and a folder
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"a": []byte("1")}})
	if _, err := s.Apply(w.ID, Change{Write: map[string][]byte{"a/b": []byte("1")}}); !errors.Is(err, ErrBadPath) {
		t.Fatalf("file/folder clash: %v", err)
	}
	// nothing of a refused change was written
	if f, _ := s.Files(w.ID); len(f) != 1 {
		t.Fatalf("files %+v", f)
	}
	if _, err := s.ReadFile(w.ID, "../a"); !errors.Is(err, ErrNoFile) {
		t.Fatal("read outside")
	}
}

func TestKindsAndServers(t *testing.T) {
	s := OpenMemory()
	if _, err := s.Create("W", Offline, []string{"https://api.example"}, Made); !errors.Is(err, ErrBadKind) {
		t.Fatal("offline widget with servers")
	}
	if _, err := s.Create("W", Kind("both"), nil, Made); !errors.Is(err, ErrBadKind) {
		t.Fatal("unknown kind")
	}
	for _, sv := range []string{"http://a.example", "https://A.example", "https://a.example/", "https://*.example", "https://u@a.example", "https://[::1]", "https://a.example:0", "https://a.example:99999", "https://", "ftp://a.example", "https://a..example"} {
		if ValidServer(sv) {
			t.Errorf("server %q accepted", sv)
		}
	}
	w, err := s.Create("Rain", Online, []string{"https://api.open-meteo.com", "wss://live.example:8443"}, Made)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetServers(w.ID, []string{"https://other.example"}); err != nil {
		t.Fatal(err)
	}
	off, _ := s.Create("Notes", Offline, nil, Made)
	if err := s.SetServers(off.ID, []string{"https://x.example"}); !errors.Is(err, ErrBadKind) {
		t.Fatal("an offline widget got servers")
	}
	if got, _ := s.Get(off.ID); got.Kind != Offline || len(got.Servers) != 0 {
		t.Fatalf("offline widget changed: %+v", got)
	}
}

func TestLibraryAndDelete(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	defer s.Close()
	if _, err := s.Create("X", Offline, nil, Library); err == nil {
		t.Fatal("Create made a library widget")
	}
	w, err := s.InstallLibrary("rain-or-not", "Rain or not", Online, []string{"https://api.open-meteo.com"})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := widgetid.FromShortName("rain-or-not")
	if w.ID != want || w.ShortName != "rain-or-not" || w.Source != Library {
		t.Fatalf("library widget %+v", w)
	}
	if _, err := s.InstallLibrary("rain-or-not", "Again", Online, nil); err == nil {
		t.Fatal("installed twice")
	}
	mustApply(t, s, w.ID, Change{Write: map[string][]byte{"index.html": []byte("x")}, Author: "library"})
	if _, err := os.Stat(filepath.Join(dir, string(w.ID)+".kv")); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, string(w.ID)+".kv")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("files left after delete")
	}
	if _, ok := s.Get(w.ID); ok {
		t.Fatal("still listed")
	}
	if _, err := s.ReadFile(w.ID, "index.html"); !errors.Is(err, ErrNotFound) {
		t.Fatal("read after delete")
	}
}

func TestMaxWidgets(t *testing.T) {
	s := OpenMemory()
	for i := range MaxWidgets {
		if _, err := s.Create(fmt.Sprint("w", i), Offline, nil, Made); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create("one more", Offline, nil, Made); !errors.Is(err, ErrLimit) {
		t.Fatal("over the widget limit")
	}
	if _, err := s.Create("\x00\u200f", Offline, nil, Made); !errors.Is(err, ErrBadName) && !errors.Is(err, ErrLimit) {
		t.Fatal("empty name")
	}
}

func TestDamagedIndex(t *testing.T) {
	dir := t.TempDir()
	good := widgetid.NewLocal()
	idx := fmt.Sprintf(`[{"id":"%s","name":"ok","kind":"offline","source":"made"},
		{"id":"NOT-AN-ID","name":"x","kind":"offline"},
		{"id":"%s","name":"y","kind":"offline","servers":["https://a.example"]},
		null]`, good, widgetid.NewLocal())
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(idx), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if l := s.List(); len(l) != 1 || l[0].ID != good {
		t.Fatalf("damaged entries kept: %+v", l)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if len(s2.List()) != 0 {
		t.Fatal("entries from a broken index")
	}
	aside, _ := filepath.Glob(filepath.Join(dir, "index.json.corrupt-*"))
	if len(aside) != 1 {
		t.Fatalf("broken index not kept aside: %v", aside)
	}
}

func TestReviewFixes(t *testing.T) {
	s := OpenMemory()
	w, err := s.Create("W", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	one := Change{Write: map[string][]byte{"index.html": []byte("1")}}
	if _, err := s.Apply(w.ID, one); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"https://a.example:+443", "https://a.example:", "https://a.example:0443", "https://a.example:65536", "https://a.example:4 3"} {
		if ValidServer(bad) {
			t.Errorf("ValidServer(%q)", bad)
		}
	}
	if !ValidServer("https://a.example:8443") {
		t.Error("port refused")
	}
	note := strings.Repeat("n", 150)
	if _, err := s.Apply(w.ID, Change{Write: map[string][]byte{"a.txt": []byte("a")}, Note: note}); err != nil {
		t.Fatal(err)
	}
	if h, _ := s.History(w.ID); len(h) == 0 || h[0].Note != note && h[len(h)-1].Note != note {
		t.Errorf("note cut: %+v", h)
	}
	s.Close()
	if s.Rename(w.ID, "X") != ErrClosed || s.Delete(w.ID) != ErrClosed {
		t.Error("write after Close")
	}
}

// A library widget installed again after a delete that left its file
// behind starts empty; default ports are refused (servers are compared
// as canonical origins).
func TestReinstallAndDefaultPort(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.InstallLibrary("pocket-garden", "Garden", Offline, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(w.ID, Change{Write: map[string][]byte{"index.html": []byte("old")}}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	old, err := os.ReadFile(filepath.Join(dir, string(w.ID)+".kv"))
	if err != nil {
		t.Fatal(err)
	}
	s, _ = Open(dir)
	if err := s.Delete(w.ID); err != nil {
		t.Fatal(err)
	}
	// the delete was cut short: the file is still there
	if err := os.WriteFile(filepath.Join(dir, string(w.ID)+".kv"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InstallLibrary("pocket-garden", "Garden", Offline, nil); err != nil {
		t.Fatal(err)
	}
	if fs, _ := s.Files(w.ID); len(fs) != 0 {
		t.Fatalf("reinstall reopened old files: %v", fs)
	}
	s.Close()
	for _, bad := range []string{"https://a.example:443", "wss://a.example:443"} {
		if ValidServer(bad) {
			t.Errorf("ValidServer(%q)", bad)
		}
	}
}

func TestRestoreFileSet(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Create("Demo", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	v1 := mustApply(t, s, w.ID, Change{Write: map[string][]byte{"index.html": []byte("one"), "first.js": []byte("a")}})
	v2 := mustApply(t, s, w.ID, Change{Write: map[string][]byte{"index.html": []byte("two"), "second.js": []byte("b")}, Delete: []string{"first.js"}})
	if _, err := s.Restore(w.ID, v2, v1); err != nil {
		t.Fatal(err)
	}
	if read(t, s, w.ID, "index.html") != "one" || read(t, s, w.ID, "first.js") != "a" {
		t.Fatal("incomplete restore")
	}
	if _, err := s.ReadFile(w.ID, "second.js"); !errors.Is(err, ErrNoFile) {
		t.Fatal("later file survived", err)
	}
	if _, err := s.Undo(w.ID); err != nil || read(t, s, w.ID, "second.js") != "b" {
		t.Fatal("undo restore", err)
	}
}

func TestPreviewTestMetadata(t *testing.T) {
	s := OpenMemory()
	defer s.Close()
	w, err := s.Create("Sample", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	tests := []PreviewTest{{Steps: []PreviewInput{{Click: "#control", Wait: 80}}, Expect: "Changed"}}
	save := func(src string, tests []PreviewTest) {
		t.Helper()
		mustApply(t, s, w.ID, Change{Write: map[string][]byte{"index.html": []byte(src)}, PreviewTests: tests})
	}
	check := func(src string, want []PreviewTest) {
		t.Helper()
		got, err := s.PreviewTests(w.ID)
		if err != nil || !reflect.DeepEqual(got, want) || read(t, s, w.ID, "index.html") != src {
			t.Fatal("source and checks diverged", got, err)
		}
		if files, err := s.Files(w.ID); err != nil || len(files) != 1 || files[0].Path != "index.html" || files[0].Size != int64(len(src)) {
			t.Fatal(files, err)
		}
	}
	save("original", tests)
	save("edited", nil)
	check("edited", tests)
	save("reset", []PreviewTest{})
	check("reset", nil)
	if _, err := s.Undo(w.ID); err != nil {
		t.Fatal(err)
	}
	check("edited", tests)
}

func TestLibraryPersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Create("Puzzle", Offline, nil, Made)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Apply(w.ID, Change{Write: map[string][]byte{"index.html": []byte("original"), "js/game.js": []byte("void 0")}, PreviewTests: []PreviewTest{{Expect: "Start"}}})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := s.Get(w.ID)
	if err = s.MarkOpened(w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.SetFavorite(w.ID, true); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(w.ID)
	if before.Invalidated() != after.Invalidated() || !before.Changed.Equal(after.Changed) {
		t.Fatal("preferences changed the revision")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	saved, ok := s.Get(w.ID)
	if !ok || !saved.Favorite || saved.LastOpened == 0 {
		t.Fatal("missing preferences")
	}
	copy, err := s.Duplicate(w.ID, "Copy")
	if err != nil || copy.ID == w.ID || copy.LastOpened != 0 || copy.Favorite {
		t.Fatal(copy, err)
	}
	if _, err = s.Apply(copy.ID, Change{Write: map[string][]byte{"index.html": []byte("new")}}); err != nil {
		t.Fatal(err)
	}
	if src, err := s.ReadFile(w.ID, "index.html"); err != nil || string(src) != "original" {
		t.Fatal("changed original", err)
	}
	if checks, err := s.PreviewTests(copy.ID); err != nil || len(checks) != 1 || checks[0].Expect != "Start" {
		t.Fatal(checks, err)
	}
	if data, err := s.ReadFile(copy.ID, "js/game.js"); err != nil || string(data) != "void 0" {
		t.Fatal("missing companion", err)
	}
}
