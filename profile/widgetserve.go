package profile

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"

	"browser/internal/widgetid"
	"browser/netload"
	"browser/profile/widgets"
)

// Serving widgets (docs/widgets.md, "Processes and serving"). The
// netload widget policy has already refused loads of app: URLs from web
// content and from other widgets before this handler runs.

// widgetMIME is the fixed table of types widgets are served with; any
// other extension is application/octet-stream. Never sniffed.
var widgetMIME = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".txt":   "text/plain; charset=utf-8",
	".md":    "text/plain; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".wasm":  "application/wasm",
	".mp3":   "audio/mpeg",
	".ogg":   "audio/ogg",
	".oga":   "audio/ogg",
	".opus":  "audio/ogg",
	".wav":   "audio/wav",
	".flac":  "audio/flac",
	".m4a":   "audio/mp4",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".vtt":   "text/vtt; charset=utf-8",
}

func widgetContentType(p string) string {
	if t, ok := widgetMIME[strings.ToLower(path.Ext(p))]; ok {
		return t
	}
	return "application/octet-stream"
}

// widgetCSP is the Content-Security-Policy every widget response
// carries: a document may add its own policy to tighten it, never to
// loosen it (both policies apply). An online widget's servers are
// added for data and media, never for code.
func widgetCSP(w widgets.Widget) string {
	var https, all []string
	if w.Kind == widgets.Online {
		for _, s := range w.Servers {
			all = append(all, s)
			if strings.HasPrefix(s, "https://") {
				https = append(https, s)
			}
		}
	}
	src := func(base string, extra []string) string {
		if len(extra) == 0 {
			return base
		}
		return base + " " + strings.Join(extra, " ")
	}
	return strings.Join([]string{
		"default-src 'self' data: blob:",
		"script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'",
		"style-src 'self' 'unsafe-inline'",
		src("connect-src 'self'", all),
		src("img-src 'self' data: blob:", https),
		src("font-src 'self' data: blob:", https),
		src("media-src 'self' data: blob:", https),
		"frame-ancestors 'none'",
		"form-action 'self'",
		"base-uri 'none'",
	}, "; ")
}

// errWidgetMissing is the error for an app: URL of no installed widget.
var errWidgetMissing = errors.New("profile: no such widget")

// widgetLookup is the netload.Loader.Widgets of the profile's loaders.
func (p *Profile) widgetLookup(o string) (netload.WidgetInfo, bool) {
	if !isWidgetOrigin(o) {
		return netload.WidgetInfo{}, false
	}
	s, err := p.Widgets()
	if err != nil || s == nil {
		return netload.WidgetInfo{}, false
	}
	w, ok := s.Get(widgetid.ID(strings.TrimPrefix(o, widgetid.Scheme+"://")))
	if !ok {
		return netload.WidgetInfo{}, false
	}
	return netload.WidgetInfo{Invalidated: w.Invalidated(), Online: w.Kind == widgets.Online, Servers: w.Servers}, true
}

// serveWidget is the app: scheme handler of the profile's loaders.
func (p *Profile) serveWidget(ctx context.Context, req *netload.Request) (*netload.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	u := req.URL
	if u == nil || !strings.EqualFold(u.Scheme, widgetid.Scheme) || !widgetid.Valid(u.Host) || u.Port() != "" || u.User != nil {
		return nil, netload.ErrInvalidURL
	}
	if req.Method != "GET" && req.Method != "HEAD" {
		return nil, netload.ErrBadMethod
	}
	s, err := p.Widgets()
	if err != nil {
		return nil, err
	}
	w, ok := s.Get(widgetid.ID(u.Host))
	if !ok {
		return nil, errWidgetMissing
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" {
		name = s.Manifest(w.ID).Start
	} else if strings.HasSuffix(name, "/") {
		name += "index.html"
	}
	final := *u
	final.Fragment, final.RawFragment = "", ""
	h := http.Header{
		"Content-Security-Policy":      {widgetCSP(w)},
		"X-Content-Type-Options":       {"nosniff"},
		"Cache-Control":                {"no-store"},
		"Referrer-Policy":              {"no-referrer"},
		"Cross-Origin-Opener-Policy":   {"same-origin"},
		"Cross-Origin-Resource-Policy": {"same-origin"},
	}
	resp := &netload.Response{WidgetInvalidated: w.Invalidated(), URL: &final, URLList: []*url.URL{&final}, Header: h}
	body, err := s.ReadFile(w.ID, name)
	switch {
	case err == nil:
		resp.Status, resp.StatusText = 200, "OK"
	case errors.Is(err, widgets.ErrNoFile):
		resp.Status, resp.StatusText = 404, "Not Found"
		body = nil
		name = "404.txt"
	default:
		return nil, err
	}
	ct := widgetContentType(name)
	h.Set("Content-Type", ct)
	if m, ok := netload.ParseMIMEType(ct); ok {
		resp.MIMEType = m
		resp.ContentType = m.Essence()
		resp.Charset = m.Param("charset")
	}
	if req.Method != "HEAD" {
		resp.Body = body
	}
	return resp, nil
}
