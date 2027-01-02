package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStandalonePage(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("packaging requires Python 3")
	}
	dir := t.TempDir()
	module := filepath.Join(dir, "browser.wasm.gz")
	var compressed bytes.Buffer
	w := gzip.NewWriter(&compressed)
	w.Write([]byte("\x00asm\x01\x00\x00\x00"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(module, compressed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	runtime, err := os.ReadFile("wasm_exec.js")
	if err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(dir, "demo.html")
	cmd := exec.Command(python, "cmd/wasmdemo/standalone.py", module, page)
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	payload := base64.StdEncoding.EncodeToString(compressed.Bytes())
	if !bytes.Contains(b, []byte(">"+payload+"</script>")) || !bytes.Contains(b, runtime) {
		t.Error("standalone page must embed the module and Go runtime verbatim")
	}
	if bytes.Contains(b, []byte("<script src=")) || bytes.Contains(b, []byte("config.json")) {
		t.Error("standalone page depends on the demo server")
	}
}
