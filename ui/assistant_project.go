package ui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"browser/profile/widgets"
	"golang.org/x/net/html"
)

// Keep the editable sources separate from the self-contained preview.
// A file patch always produces a new snapshot, including on a failed test.
type appProject struct {
	entry string
	files map[string]string
}

const projectFilesSchema = `"files":{"type":"object","description":"Optional partial file update. Keys are project-relative paths. Values are complete JS, CSS or SVG text, or base64 PNG, JPEG or WAV. Use empty string to remove a file. Reference files directly from HTML src or stylesheet href. Omitted files stay unchanged. Up to 16 companion files and 128 KiB total.","additionalProperties":{"type":"string"}}`

var projectTypes = map[string]string{".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".wav": "audio/wav"}

func projectBinary(file string) bool {
	switch path.Ext(file) {
	case ".png", ".jpg", ".jpeg", ".wav":
		return true
	}
	return false
}

func (d *appDraft) project() appProject {
	if d == nil {
		return appProject{}
	}
	return appProject{d.html, d.files}
}

func (p appProject) source() string {
	if len(p.files) == 0 {
		return p.entry
	}
	files := maps.Clone(p.files)
	for file := range files {
		if projectBinary(file) {
			files[file] = "[binary asset retained locally]"
		}
	}
	raw, _ := json.Marshal(files)
	return p.entry + "\nCompanion files (JSON):\n" + string(raw)
}

func (p appProject) patch(entry string, files map[string]string) (appProject, error) {
	next, _, err := p.patchSized(entry, files)
	return next, err
}

func (p appProject) patchSized(entry string, files map[string]string) (appProject, int, error) {
	if entry != "" {
		p.entry = entry
	}
	if !validPreviewHTML(p.entry) {
		return appProject{}, 0, errors.New("provide a complete HTML document under 128 KiB")
	}
	if len(files) > 32 {
		return appProject{}, 0, errors.New("too many file changes")
	}
	if len(files) > 0 {
		next := make(map[string]string)
		maps.Copy(next, p.files)
		for file, body := range files {
			if !widgets.ValidPath(file) || projectTypes[path.Ext(file)] == "" {
				return appProject{}, 0, fmt.Errorf("unsupported project path %q", file)
			}
			if body == "" {
				delete(next, file)
			} else {
				next[file] = body
			}
		}
		p.files = next
	}
	data, err := p.contents()
	if err != nil {
		return appProject{}, 0, err
	}
	size := 0
	for _, body := range data {
		size += len(body)
	}
	return p, size, nil
}

func (p appProject) contents() (map[string][]byte, error) {
	if len(p.files) > 16 {
		return nil, errors.New("at most 16 companion files")
	}
	out := map[string][]byte{"index.html": []byte(p.entry)}
	size := len(p.entry)
	for file, body := range p.files {
		if !widgets.ValidPath(file) || projectTypes[path.Ext(file)] == "" || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
			return nil, errors.New("invalid app file")
		}
		if projectBinary(file) {
			data, err := base64.StdEncoding.DecodeString(body)
			if err != nil {
				return nil, fmt.Errorf("invalid base64 for %s", file)
			}
			out[file] = data
		} else {
			out[file] = []byte(body)
		}
		size += len(out[file])
		if size > previewLimit {
			return nil, errors.New("app project exceeds 128 KiB")
		}
	}
	return out, nil
}

// Resolve only direct HTML resources. Keep the existing data-only loader
// and sandbox for both visible and disposable pages.
func (p appProject) preview() (string, error) {
	z := html.NewTokenizer(strings.NewReader(p.entry))
	var b strings.Builder
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			if z.Err() != io.EOF {
				return "", z.Err()
			}
			return b.String(), nil
		}
		raw := string(z.Raw())
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			tok := z.Token()
			key := ""
			switch tok.Data {
			case "script", "img", "audio", "source":
				key = "src"
			case "link":
				for _, a := range tok.Attr {
					for _, rel := range strings.Fields(a.Val) {
						if a.Key == "rel" && strings.EqualFold(rel, "stylesheet") {
							key = "href"
						}
					}
				}
			}
			for i, a := range tok.Attr {
				if key == "" || a.Key != key {
					continue
				}
				ref := strings.TrimSpace(a.Val)
				if ref == "" || strings.Contains(ref, ":") || strings.HasPrefix(ref, "//") {
					continue
				}
				file, _, _ := strings.Cut(ref, "?")
				file, _, _ = strings.Cut(file, "#")
				file = strings.TrimPrefix(strings.TrimPrefix(file, "./"), "/")
				body, ok := p.files[file]
				if !ok {
					return "", fmt.Errorf("missing project file %.256q", file)
				}
				tok.Attr[i].Val = projectDataURL(file, body)
				raw = tok.String()
				break
			}
		}
		if b.Len()+len(raw) > previewLimit*2 {
			return "", errors.New("expanded preview exceeds 256 KiB")
		}
		b.WriteString(raw)
	}
}

func projectDataURL(file, body string) string {
	if !projectBinary(file) {
		body = base64.StdEncoding.EncodeToString([]byte(body))
	}
	return "data:" + projectTypes[path.Ext(file)] + ";base64," + body
}

var previewScriptURL = regexp.MustCompile(`data:text/javascript;base64,[A-Za-z0-9+/]+=*`)

// Keep filenames and line numbers in the limited console report. Otherwise
// the first embedded script URL can fill the whole diagnostic with base64.
func previewScriptLocations(msg string, files map[string]string) string {
	if !strings.Contains(msg, "data:text/javascript;base64,") {
		return msg
	}
	names := make(map[string]string)
	for file, body := range files {
		if path.Ext(file) == ".js" {
			key := projectDataURL(file, body)
			if old := names[key]; old == "" || file < old {
				names[key] = file
			}
		}
	}
	return previewScriptURL.ReplaceAllStringFunc(msg, func(url string) string {
		if name := names[url]; name != "" {
			return name
		}
		return url
	})
}
