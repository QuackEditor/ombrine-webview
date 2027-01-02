package engine

import (
	"browser/dom"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A late <image> of an inline <svg>: the tile cache keeps its bands where
// the place is certain, drops them elsewhere, and in both cases shows what
// painting everything again shows.
func TestInlineSVGImageKeepsBands(t *testing.T) {
	const im = `<image href="/i.png" width="50" height="50"/>`
	svg := func(attrs, body string) string {
		return `<svg width="50" height="50" ` + attrs + `>` + body + `</svg>`
	}
	plain := svg("", im)
	for _, c := range []struct {
		name string
		keep bool
		html string
	}{
		{"plain", true, plain},
		{"group", true, svg("", `<g opacity=".5"><g>`+im+`</g></g>`)},
		{"clip-path by reference on the image", true, svg("", `<clipPath id="c"><circle cx="25" cy="25" r="20"/></clipPath>`+`<image href="/i.png" width="50" height="50" clip-path="url(#c)"/>`)},
		{"clip path in another svg", true, svg("", `<image href="/i.png" width="50" height="50" clip-path="url(#c)"/>`) + svg("", `<defs><clipPath id="c"><circle cx="25" cy="25" r="20"/></clipPath></defs>`)},
		{"clip path larger than the svg", true, svg("", `<clipPath id="c"><rect x="-90" y="-90" width="900" height="900"/></clipPath><image href="/i.png" x="-40" y="-40" width="500" height="500" clip-path="url(#c)"/>`)},
		{"nested svg", true, svg("", `<svg x="10" width="30" height="30">`+im+`</svg>`)},
		{"clip-path on the image", true, svg("", `<clipPath id="c"><circle cx="25" cy="25" r="20"/></clipPath><g clip-path="inset(5px)">`+im+`</g>`)},
		{"opacity", true, `<div style="opacity:.5">` + plain + `</div>`},
		{"rounded clip", true, `<div style="border-radius:20px;overflow:hidden;width:40px;height:40px">` + plain + `</div>`},
		{"scroller", true, `<div id="sc" style="overflow:auto;height:60px;width:100px"><div style="height:30px"></div>` + plain + `<div style="height:300px"></div></div>`},
		{"covered", true, plain + `<div style="position:relative;top:-30px;background:rgba(0,0,255,.5)">over it</div>`},
		{"shadow tree", true, `<div><template shadowrootmode="open"><p><slot></slot></p></template>` + plain + `</div>`},
		{"in a shadow tree", true, `<div><template shadowrootmode="open">` + plain + `</template></div>`},
		{"below the fold", true, `<div style="height:900px"></div>` + plain},
		{"twice", true, plain + plain},
		// (the frame document has its own state: the bands stay without
		// svgtiles.go too, the row is for the pixels)
		{"iframe", true, `<iframe style="border:0" width="60" height="60" srcdoc='` + plain + `'></iframe>`},

		{"id on the image", false, svg("", `<image id="x" href="/i.png" width="50" height="50"/>`)},
		{"use", false, svg("", `<use href="#x"/>`) + svg("", `<g id="x">`+im+`</g>`)},
		{"symbol", false, svg("", `<use href="#x"/><symbol id="x">`+im+`</symbol>`)},
		{"defs", false, svg("", `<use href="#x"/><defs><g id="x">`+im+`</g></defs>`)},
		{"mask of an element", false, `<div style="mask:url(#m);background:red;height:40px">m</div>` + svg("", `<mask id="m">`+im+`</mask>`)},
		{"pattern", false, svg("", `<pattern id="p" width="1" height="1">`+im+`</pattern><rect width="50" height="50" fill="url(#p)"/>`)},
		{"feImage", false, `<div style="filter:url(#f);height:40px;background:red"></div>` + svg("", `<filter id="f"><feImage href="#x"/></filter><g id="x">`+im+`</g>`)},
		// (the rows above are refused by their id already: without one
		// the image is not even loaded; this one only by its name)
		{"foreignObject", false, svg("", `<foreignObject width="50" height="50"><svg xmlns="http://www.w3.org/2000/svg">`+im+`</svg></foreignObject>`)},
		{"overflow visible", false, svg(`style="overflow:visible"`, `<image href="/i.png" x="60" width="50" height="50"/>`)},
		{"fixed", false, `<div style="position:fixed;top:5px">` + plain + `</div>`},
		{"sticky", false, `<div style="position:sticky;top:0">` + plain + `</div>`},
		{"filter", false, `<div style="filter:blur(4px)">` + plain + `</div>`},
		{"filter on the svg", false, svg(`style="filter:drop-shadow(30px 30px 2px blue)"`, im)},
		{"backdrop-filter", false, `<div style="backdrop-filter:blur(2px)">` + plain + `</div>`},
		{"mask", false, `<div style="mask-image:linear-gradient(#000,transparent)">` + plain + `</div>`},
		{"clip-path by reference", false, `<div style="clip-path:url(#c)">` + plain + `</div>` + svg("", `<clipPath id="c"><circle cx="25" cy="25" r="20"/></clipPath>`)},
		{"clip-path by reference on a group", false, svg("", `<clipPath id="c"><circle cx="25" cy="25" r="20"/></clipPath><g clip-path="url(#c)">`+im+`</g>`)},
		{"too many", false, strings.Repeat(plain, maxBgNodes+1)},
		{"SVG document", false, `<svg xmlns="http://www.w3.org/2000/svg" width="300" height="6000" style="overflow:hidden">` + im + `</svg>`},
		{"transform", false, `<div style="transform:rotate(20deg);width:50px">` + plain + `</div>`},
		{"rotate", false, `<div style="rotate:20deg;width:50px">` + plain + `</div>`},
		{"SVG image", false, svg("", `<image href="/i.svg" width="50" height="50"/>`)},
		{"also a background", false, plain + `<div style="background:url(/i.png);height:30px"></div>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			release, asked := make(chan struct{}), make(chan struct{}, 8)
			img := solidPNG(t, 20, 20, color.NRGBA{255, 0, 0, 255})
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/i.png", "/i.svg":
					asked <- struct{}{}
					<-release
					if r.URL.Path == "/i.svg" {
						w.Header().Set("Content-Type", "image/svg+xml")
						fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="50" height="50"><rect width="50" height="50" fill="red"/></svg>`)
						return
					}
					w.Header().Set("Content-Type", "image/png")
					w.Write(img)
				default:
					if strings.HasPrefix(c.html, "<svg xmlns") {
						w.Header().Set("Content-Type", "application/xml")
						fmt.Fprint(w, c.html)
						return
					}
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<!DOCTYPE html><body><p>before</p>`+c.html+`<div style="height:6000px">after</div>`)
				}
			}))
			defer s.Close()
			tp := newTestPage(t, false, func(*Config) {})
			tp.Navigate(s.URL + "/")
			select {
			case <-asked:
			case <-time.After(10 * time.Second):
				close(release)
				t.Fatal("the image was not requested")
			}
			// (the page is not idle while the image loads: wait until no more
			// bands are added)
			n, same := 0, 0
			tp.waitFor("tiles", func(d *Doc) bool {
				if k := len(d.ds.p.tiles.bands); k != n || k == 0 || !d.ds.parseDone {
					n, same = k, 0
				}
				same++
				return same > 20
			})
			// snapshot copies the clean bands
			snapshot := func(d *Doc) (bands map[int]*tileBand, pix map[int][]byte) {
				bands, pix = map[int]*tileBand{}, map[int][]byte{}
				for k, b := range d.ds.p.tiles.bands {
					bands[k] = b
					if b.valid && len(b.dirty) == 0 {
						pix[k] = bytes.Clone(b.img.Pix)
					}
				}
				return
			}
			var before, after map[int]*tileBand
			var empty, got, want map[int][]byte
			var low *lowBand
			var loads uint64
			tp.do(func(d *Doc) {
				before, empty = snapshot(d)
				loads = d.ds.loadGen
				d.ds.p.tiles.paintLow(d.ds, d.ds.tree, 0)
				if low = d.ds.p.tiles.low[0]; low == nil { // (without the image)
					t.Error("no low-resolution band to check")
				}
			})
			close(release)
			tp.waitFor("the image", func(d *Doc) bool {
				for _, e := range d.ds.images {
					if e.state == imgLoading {
						return false
					}
				}
				return true
			})
			tp.idle()
			tp.do(func(d *Doc) {
				after, got = snapshot(d)
				if d.ds.p.tiles.stats.direct > 0 && len(after) == 0 {
					t.Error("not painted from the tile cache")
				}
				if d.ds.p.tiles.low[0] == low && c.name != "iframe" {
					t.Error("the low-resolution band without the image is still there")
				}
				loads = d.ds.loadGen - loads
				d.ds.loadGen++ // paint everything again
				d.ds.p.dirty = true
			})
			tp.idle()
			tp.do(func(d *Doc) { _, want = snapshot(d) })
			kept := 0
			for k, b := range before {
				if after[k] == b {
					kept++
				}
			}
			if c.keep && kept != len(before) || !c.keep && kept != 0 {
				t.Errorf("%d of %d bands kept, want kept: %v (loadGen moved by %d)", kept, len(before), c.keep, loads)
			}
			compared, changed := 0, 0
			for k, p := range want {
				if g, ok := got[k]; ok {
					compared++
					if !bytes.Equal(g, p) {
						t.Errorf("band %d differs from a full repaint", k)
					}
				}
				if e, ok := empty[k]; ok && !bytes.Equal(e, p) {
					changed++
				}
			}
			t.Logf("kept %d of %d, compared %d, changed by the image %d", kept, len(before), compared, changed)
			if compared == 0 || c.keep && changed == 0 {
				t.Errorf("compared %d bands, the image changed %d: the check shows nothing", compared, changed)
			}
		})
	}
}

// An element with the same image as its background is out of the document
// when the image arrives, and back before the next frame: it is painted.
func TestInlineSVGImageDetachedUser(t *testing.T) {
	for i := range 4 { // (the users are visited in random order)
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			release, asked := make(chan struct{}), make(chan struct{}, 8)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/i.png" {
					asked <- struct{}{}
					<-release
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<!DOCTYPE html><body style="margin:0"><div id="d" style="background:url(/i.png);height:30px"></div>`+
					`<svg width="50" height="50"><image href="/i.png" width="50" height="50"/></svg><div style="height:3000px">after</div>`)
			}))
			defer s.Close()
			defer close(release)
			tp := newTestPage(t, false, func(*Config) {})
			tp.Navigate(s.URL + "/")
			select {
			case <-asked:
			case <-time.After(10 * time.Second):
				t.Fatal("the image was not requested")
			}
			red := func(d *Doc) bool {
				b := d.ds.p.tiles.bands[0]
				if b == nil || !b.valid || len(b.dirty) != 0 {
					return false
				}
				i := b.img.PixOffset(b.img.Rect.Min.X+5, b.img.Rect.Min.Y+5)
				return b.img.Pix[i] == 255 && b.img.Pix[i+1] == 0 && b.img.Pix[i+2] == 0
			}
			tp.waitFor("both users", func(d *Doc) bool {
				for _, e := range d.ds.images {
					b := d.ds.p.tiles.bands[0]
					return d.ds.parseDone && len(e.bgNodes) == 2 && b != nil && b.valid && len(b.dirty) == 0
				}
				return false
			})
			tp.do(func(d *Doc) {
				if red(d) {
					t.Error("painted before the image arrived: the check shows nothing")
				}
				im := image.NewRGBA(image.Rect(0, 0, 20, 20))
				for i := 0; i < len(im.Pix); i += 4 {
					im.Pix[i], im.Pix[i+3] = 255, 255
				}
				el := d.ds.doc.GetElementByID("d")
				par, next := el.Parent, el.NextSibling
				el.Remove()
				for _, e := range d.ds.images {
					e.state, e.img = imgOK, im
					d.ds.imageArrived(e)
				}
				if err := par.InsertBefore(el, next); err != nil {
					t.Error(err)
				}
				d.ds.p.dirty = true
			})
			tp.waitFor("the background", red)
		})
	}
}

// The image arrives and its element is moved before the next frame: the
// second look (repaintBgUsers) keeps the bands where the place is still
// certain and drops them elsewhere, without another layout.
func TestInlineSVGImageMovedBeforeFrame(t *testing.T) {
	t.Parallel()
	const page = `<div id="a"><svg width="60" height="60" style="display:block"><g><image href="/i.png" width="60" height="60"/></g></svg></div>` +
		`<div id="b"><svg width="60" height="60" style="display:block"><g></g></svg></div>` +
		`<div id="c"><svg width="60" height="60" style="display:block"><symbol id="s"></symbol><use href="#s"/></svg></div><div style="height:3000px">after</div>`
	for _, c := range []struct {
		name, before, to string // parents of the image at the arrival (none: out) and at the frame
		keep             bool
		y                int // red then
	}{
		{"stays", "a", "a", true, 10},
		{"back in its place", "", "a", true, 10},
		{"to another svg", "a", "b", true, 70},
		{"out, then to another svg", "", "b", true, 70},
		{"into a symbol", "a", "c", false, 130},
		{"out, then into a symbol", "", "c", false, 130},
	} {
		t.Run(c.name, func(t *testing.T) {
			tp := bgDetachedPage(t, page)
			var before map[int]*tileBand
			layouts := 0
			tp.do(func(d *Doc) {
				ds := d.ds
				before = maps.Clone(ds.p.tiles.bands)
				group := func(id string) *dom.Node { // the first child of the <svg>
					return ds.doc.GetElementByID(id).FirstChild.FirstChild
				}
				el := group("a").FirstChild
				move := func(id string) {
					if id == "" {
						el.Remove()
					} else if g := group(id); el.Parent != g {
						el.Remove()
						g.AppendChild(el)
					}
				}
				move(c.before)
				arriveRed(ds)
				move(c.to)
				ds.p.dirty = true
				layouts = ds.layouts
			})
			if px := tp.framePixel(10, c.y); px != red {
				t.Errorf("pixel %v, want red", px)
			}
			tp.do(func(d *Doc) {
				d.ds.p.dirty = true // (a layout left over would come now)
			})
			tp.idle()
			tp.do(func(d *Doc) {
				kept := 0
				for k, b := range before {
					if d.ds.p.tiles.bands[k] == b {
						kept++
					}
				}
				if len(before) == 0 || c.keep && kept != len(before) || !c.keep && kept != 0 {
					t.Errorf("%d of %d bands kept, want kept: %v", kept, len(before), c.keep)
				}
				if n := d.ds.layouts - layouts; n != 1 {
					t.Errorf("%d layouts, want 1", n)
				}
			})
		})
	}
}
