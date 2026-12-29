package engine

import (
	"math"

	"browser/dom"
)

// applyEffectiveDPR switches p.dpr (or the mobile viewport's base DPR)
// to effectiveDPR() if it differs (loop goroutine).
func (p *Page) applyEffectiveDPR() {
	if p.responsive.owner != nil {
		p.fitResponsive()
		return
	}
	dpr := p.effectiveDPR()
	if !(dpr > 0) {
		return
	}
	if p.vv.on {
		p.vv.mu.Lock()
		same := math.Abs(p.vv.baseDPR-dpr) < 1e-9
		p.vv.mu.Unlock()
		if !same {
			p.vvSetBase(dpr)
		}
		return
	}
	if math.Abs(p.dpr-dpr) < 1e-9 {
		return
	}
	p.dpr = dpr
	p.comp.invalidate()
	if p.cur != nil {
		p.cur.viewportChanged()
	}
	p.invalidate()
}

// frameSrcAttr is the attribute holding a frame element's URL.
func frameSrcAttr(n *dom.Node) string {
	if n.IsHTMLElement("object") {
		return "data"
	}
	return "src"
}

// unsupportedText are text/* types Chromium downloads rather than shows
// (blink's kUnsupportedTextTypes).
var unsupportedText = map[string]bool{
	"text/calendar": true, "text/x-calendar": true, "text/x-vcalendar": true, "text/vcalendar": true,
	"text/vcard": true, "text/x-vcard": true, "text/directory": true, "text/ldif": true, "text/qif": true,
	"text/x-qif": true, "text/x-csv": true, "text/x-vcf": true, "text/rtf": true,
	"text/comma-separated-values": true, "text/csv": true, "text/tab-separated-values": true, "text/tsv": true,
	"text/ofx": true, "text/vnd.sun.j2me.app-descriptor": true, "text/x-ms-iqy": true, "text/x-ms-odc": true,
	"text/x-ms-rqy": true, "text/x-ms-contact": true,
}

// renderableImages are the image types the image viewer document shows
// (our decoders: imagecodec).
var renderableImages = map[string]bool{
	"image/png": true, "image/apng": true, "image/jpeg": true, "image/jpg": true, "image/pjpeg": true,
	"image/gif": true, "image/webp": true, "image/bmp": true, "image/x-bmp": true, "image/x-ms-bmp": true,
	"image/x-icon": true, "image/vnd.microsoft.icon": true, "image/avif": !embeddedBuild, "image/svg+xml": true,
}

// downloadAttr returns the download attribute of a hyperlink.
func downloadAttr(n *dom.Node) (string, bool) {
	if !n.IsHTMLElement("a") && !n.IsHTMLElement("area") {
		return "", false
	}
	return n.GetAttribute("download")
}

type bookViewer struct {
	key              string
	spacing, percent int
	progress         *dom.Node
	pending, changed bool
	swipe            bool
	x, y             float64
}
