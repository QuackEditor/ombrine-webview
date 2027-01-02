package broker

import (
	"path"
	"strings"

	"browser/download"
	"browser/internal/dataview"
	"browser/netload"
)

// isDownload reports whether a navigation response is a download, not a
// document: the engine's decision (engine/downloads.go mustDownload,
// canRender, bookType, isComic), which the broker must share. A response
// the engine downloads must never become a document record here: the
// tab would get that origin's authority, and the address bar would name
// it over the page still shown. Keep in step with the engine.
//
// top: a top-level navigation, which may preview a CSV or TSV table
// (engine inlineTable); a frame downloads it.
func isDownload(resp *netload.Response, top bool) bool {
	if resp.Status < 200 || resp.Status > 299 || resp.Status == 204 || resp.Status == 205 {
		return false
	}
	if cd := resp.Header.Values("Content-Disposition"); len(cd) > 0 && download.ParseContentDisposition(cd[0]).Attachment {
		return true
	}
	ct := strings.ToLower(strings.TrimSpace(resp.ContentType))
	if bookFile(resp, ct) || comicFile(resp, ct) || top && dataview.CSV(ct) {
		return false
	}
	return !renderable(ct)
}

// bookFile: the e-book viewer's (engine bookType), by type or, for
// generic types, by extension. The engine shows a top-level book in an
// opaque sandbox (archiveSandbox), so the broker records it opaque.
func bookFile(resp *netload.Response, ct string) bool {
	switch ct {
	case "application/epub+zip", "application/x-fictionbook+xml", "application/fb2+xml", "application/x-fictionbook":
		return true
	case "", "application/octet-stream", "application/zip", "application/x-zip-compressed", "application/xml", "text/xml", "text/plain":
		if resp.URL == nil {
			return false
		}
		switch strings.ToLower(path.Ext(resp.URL.Path)) {
		case ".epub", ".fb2":
			return true
		}
	}
	return false
}

// comicFile: the comic viewer's (engine isComic).
func comicFile(resp *netload.Response, ct string) bool {
	switch ct {
	case "application/vnd.comicbook+zip", "application/x-cbz":
		return true
	case "application/zip", "application/octet-stream", "application/x-zip-compressed":
		return resp.URL != nil && strings.EqualFold(path.Ext(resp.URL.Path), ".cbz")
	}
	return false
}

// unsupportedText are text/* types downloaded rather than shown.
var unsupportedText = map[string]bool{
	"text/calendar": true, "text/x-calendar": true, "text/x-vcalendar": true, "text/vcalendar": true,
	"text/vcard": true, "text/x-vcard": true, "text/directory": true, "text/ldif": true, "text/qif": true,
	"text/x-qif": true, "text/x-csv": true, "text/x-vcf": true, "text/rtf": true,
	"text/comma-separated-values": true, "text/csv": true, "text/tab-separated-values": true, "text/tsv": true,
	"text/ofx": true, "text/vnd.sun.j2me.app-descriptor": true, "text/x-ms-iqy": true, "text/x-ms-odc": true,
	"text/x-ms-rqy": true, "text/x-ms-contact": true,
}

var renderableImages = map[string]bool{
	"image/png": true, "image/apng": true, "image/jpeg": true, "image/jpg": true, "image/pjpeg": true,
	"image/gif": true, "image/webp": true, "image/bmp": true, "image/x-bmp": true, "image/x-ms-bmp": true,
	"image/x-icon": true, "image/vnd.microsoft.icon": true, "image/avif": true, "image/svg+xml": true,
}

func renderable(ct string) bool {
	switch {
	case ct == "" || ct == "text/html" || ct == "application/xhtml+xml" || ct == "application/xml" || ct == "text/xml" || strings.HasSuffix(ct, "+xml"):
		return true
	case ct == "application/pdf" || ct == "application/x-pdf" || ct == "application/acrobat" || ct == "text/pdf" || ct == "text/x-pdf":
		return true
	case strings.HasPrefix(ct, "image/"):
		return renderableImages[ct]
	case strings.HasPrefix(ct, "text/"):
		return !unsupportedText[ct]
	case dataview.JSON(ct) || ct == "application/javascript" || ct == "application/x-javascript" || ct == "application/ecmascript":
		return true
	}
	return false
}

// DownloadResponse is the engine-equivalent attachment decision for trusted callers.
func DownloadResponse(r *netload.Response, top bool) bool { return r != nil && isDownload(r, top) }
