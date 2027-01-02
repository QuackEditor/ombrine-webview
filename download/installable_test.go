package download

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// withInstallable makes .apk installable for one test, as on Android.
func withInstallable(t *testing.T) {
	SetInstallable("apk")
	t.Cleanup(func() { SetInstallable() })
}

func downloadKept(t *testing.T, m *Manager, url string) int64 {
	t.Helper()
	m.Start(Request{URL: mustParse(t, url), UserInitiated: true})
	id := lastID(m)
	it := waitItem(t, m, id, finished)
	if it.State != StateWarning || it.Warning != WarnDangerous {
		t.Fatalf("an APK needs the Keep step: %+v", it)
	}
	m.Keep(id)
	waitItem(t, m, id, func(it Item) bool { return it.State == StateComplete })
	return id
}

func TestInstallableAPK(t *testing.T) {
	zip := append([]byte("PK\x03\x04"), payload(600)...)
	open := func(m *Manager, id int64, confirmed bool) (string, error) {
		var got string
		err := m.OpenWith(id, confirmed, func(p string) error { got = p; return nil })
		return got, err
	}

	// off Android an APK stays refused
	srv := httptest.NewServer(&fileServer{data: zip, name: "app.apk", ctype: apkMIME})
	defer srv.Close()
	m, _ := newTestManager(t, t.TempDir(), nil)
	id := downloadKept(t, m, srv.URL)
	if _, err := open(m, id, true); err != ErrExecutable {
		t.Fatalf("desktop: Open(apk) = %v, want ErrExecutable", err)
	}

	withInstallable(t)
	dir := t.TempDir()
	m, _ = newTestManager(t, dir, nil)
	id = downloadKept(t, m, srv.URL)
	if it, _ := m.Get(id); it.Executable {
		t.Error("an installable APK is shown as never-open")
	}
	if _, err := open(m, id, false); err != ErrNeedsConfirm {
		t.Errorf("unconfirmed Open = %v, want ErrNeedsConfirm", err)
	}
	if p, err := open(m, id, true); err != nil || filepath.Base(p) != "app.apk" {
		t.Errorf("confirmed Open = %q, %v", p, err)
	}

	// the file changed into a program after the download: refused
	p, _ := open(m, id, true)
	if err := os.WriteFile(p, append([]byte("\x7fELF\x02\x01\x01\x00"), payload(100)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := open(m, id, true); err != ErrExecutable {
		t.Errorf("ELF named .apk: %v", err)
	}
	// not a zip: refused
	if err := os.WriteFile(p, payload(100), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := open(m, id, true); err != ErrExecutable {
		t.Errorf("non-zip .apk: %v", err)
	}

	// declared as another executable type: refused
	srv2 := httptest.NewServer(&fileServer{data: zip, name: "app.apk", ctype: "application/x-msdownload"})
	defer srv2.Close()
	id = downloadKept(t, m, srv2.URL)
	if _, err := open(m, id, true); err != ErrExecutable {
		t.Errorf("apk declared as a Windows program: %v", err)
	}

	// other Android package types stay refused
	srv3 := httptest.NewServer(&fileServer{data: zip, name: "bundle.aab"})
	defer srv3.Close()
	id = downloadKept(t, m, srv3.URL)
	if _, err := open(m, id, true); err != ErrExecutable {
		t.Errorf("aab: %v", err)
	}
}
