package main

import (
	"archive/zip"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestChromiumExtension(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("packaging requires Python 3")
	}
	dir := t.TempDir()
	module := filepath.Join(dir, "browser.wasm.gz")
	if err := os.WriteFile(module, []byte("test module"), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "chromium.zip")
	cmd := exec.Command(python, "cmd/wasmdemo/chromium.py", module, "0.6.0-preview", output)
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	z, err := zip.OpenReader(output)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, name := range []string{"browser.wasm.gz", "wasm_exec.js", "index.html", "launch.js", "style.css", "background.js", "icon-48.png", "icon-128.png", "LICENSE", "THIRD_PARTY_NOTICES.md"} {
		if _, err := fs.Stat(&z.Reader, name); err != nil {
			t.Error(err)
		}
	}
	f, err := z.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var m struct {
		Version  string
		Name     string   `json:"version_name"`
		Required []string `json:"host_permissions"`
		Optional []string `json:"optional_host_permissions"`
	}
	if err := json.NewDecoder(f).Decode(&m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.6.0" || m.Name != "0.6.0-preview" || len(m.Required) != 0 || len(m.Optional) != 1 || m.Optional[0] != "https://*/*" {
		t.Errorf("unexpected version or host access: %+v", m)
	}
}
