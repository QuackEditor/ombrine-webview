package layout

import (
	"reflect"
	"testing"

	"browser/css"
	"browser/dom"
	"browser/html"
	"browser/resource"
	"browser/style"
)

const svgSpritePage = `<!DOCTYPE html><style>.ic{width:40px;height:40px} .blue path{fill:blue}</style>
<svg style="display:none"><defs>
<linearGradient id=g><stop id=s0 offset=0 stop-color=red /><stop offset=1 stop-color=yellow /></linearGradient>
<linearGradient id=g2 href="#g" x2="0.5" />
<marker id=m markerWidth=4 markerHeight=4 refX=2 refY=2><circle id=mc cx=2 cy=2 r=2 fill=green /></marker>
<clipPath id=cp><rect id=cr width=5 height=5 /></clipPath>
<mask id=mk><rect id=mr width=10 height=10 fill=white /></mask>
</defs>
<symbol id=icon viewBox="0 0 10 10"><path id=ip d="M1 1h8v8h-8z" fill="url(#g2)" /></symbol>
<symbol id=icon2 viewBox="0 0 10 10"><use href="#icon" /><circle id=c2 cx=5 cy=5 r=2 fill=navy /></symbol>
</svg>
<div id=d><svg class=ic id=a><use href="#icon" /></svg>
<svg class=ic id=b><use id=u href="#icon2" /></svg>
<svg class=ic id=c viewBox="0 0 10 10"><polyline points="1,1 5,9 9,1" stroke=black fill=none marker-mid="url(#m)" /></svg>
<svg class=ic id=e viewBox="0 0 10 10"><g clip-path="url(#cp)" mask="url(#mk)"><rect width=10 height=10 fill=red /></g></svg></div>`

// Inline SVG icons that use same-document sprites get signatures that
// stay the same while nothing changes and follow the referenced content
// (RenderSVG paints the referenced subtrees: pixels are not checked here,
// resource.Null does not render SVG).
func TestSVGSigFollowsReferences(t *testing.T) {
	vp := Viewport{W: 400, H: 300, DPR: 1}
	type mut struct {
		name    string
		f       func(doc *dom.Document)
		changes []string // the icons whose signature must change
	}
	muts := []mut{
		{"nothing", func(doc *dom.Document) {}, nil},
		{"path d", func(doc *dom.Document) { doc.GetElementByID("ip").SetAttribute("d", "M2 2h6v6h-6z") }, []string{"a", "b"}},
		{"gradient stop", func(doc *dom.Document) { doc.GetElementByID("s0").SetAttribute("stop-color", "lime") }, []string{"a", "b"}},
		{"nested use", func(doc *dom.Document) { doc.GetElementByID("c2").SetAttribute("fill", "orange") }, []string{"b"}},
		{"use target", func(doc *dom.Document) { doc.GetElementByID("u").SetAttribute("href", "#icon") }, []string{"b"}},
		{"marker", func(doc *dom.Document) { doc.GetElementByID("mc").SetAttribute("fill", "purple") }, []string{"c"}},
		{"path display", func(doc *dom.Document) { doc.GetElementByID("ip").SetAttribute("style", "display:none") }, []string{"a", "b"}},
		{"clip path", func(doc *dom.Document) { doc.GetElementByID("cr").SetAttribute("width", "6") }, []string{"d"}},
		{"mask", func(doc *dom.Document) { doc.GetElementByID("mr").SetAttribute("fill", "gray") }, []string{"d"}},
		{"new child", func(doc *dom.Document) {
			c, _ := doc.CreateElementNS(dom.NamespaceSVG, "circle")
			c.SetAttribute("r", "3")
			doc.GetElementByID("icon").AppendChild(c)
		}, []string{"a", "b"}},
	}
	for _, m := range muts {
		doc := html.ParseString(svgSpritePage, html.ParseOptions{})
		r := style.NewResolver(doc)
		r.SetMedia(css.MediaEnv{Width: vp.W, Height: vp.H, DPR: 1})
		doc.AddObserver(r.NoteMutation)
		tr := Layout(doc, r, resource.Null{}, vp)
		cur := tr
		doc.AddObserver(func(rec dom.MutationRecord) { cur.NoteMutation(rec) })
		// icon id -> signatures, by the x of the icon's rect
		sigs := func(tr *Tree) map[string][]uint64 {
			out := map[string][]uint64{}
			for _, v := range tr.VolatileItems() {
				if v.Sig == 0 {
					t.Errorf("%s: volatile item %v has no signature", m.name, v.Rect)
				}
				id := string(rune('a' + int(v.Rect.Min.X-6)/44))
				out[id] = append(out[id], v.Sig)
			}
			return out
		}
		s0 := sigs(tr)
		if len(s0) != 4 {
			t.Fatalf("%s: icons %v, want a, b, c and d", m.name, s0)
		}
		m.f(doc)
		ntr := Relayout(tr, doc, r, resource.Null{}, vp)
		s1 := sigs(ntr)
		for id, v := range s0 {
			want := false
			for _, c := range m.changes {
				want = want || c == id
			}
			if got := !reflect.DeepEqual(v, s1[id]); got != want {
				t.Errorf("%s: icon %s signature changed %v, want %v", m.name, id, got, want)
			}
		}
	}
}

func TestSVGFragment(t *testing.T) {
	for u, want := range map[string]string{
		"#a": "a", " url(#b) ": "b", `url("#c")`: "c", "url('#d')": "d",
		"": "", "#": "", "x.svg#a": "", "url(x.svg#a)": "", "url(#a) url(#b)": "", "url(#a": "",
	} {
		got, ok := svgFragment(u)
		if ok != (want != "") || got != want {
			t.Errorf("svgFragment(%q) = %q, %v; want %q", u, got, ok, want)
		}
	}
}

func TestSVGDocRef(t *testing.T) {
	doc := html.ParseString(`<!DOCTYPE html><p>x`, html.ParseOptions{})
	doc.URL = "https://example.com/watch?v=1#t"
	for u, want := range map[string]string{
		"https://example.com/watch?v=1#cp": "#cp",
		"https://example.com/other#cp":     "https://example.com/other#cp",
		"#cp":                              "#cp",
		"https://example.com/watch?v=1":    "https://example.com/watch?v=1",
	} {
		if got := svgDocRef(doc, u); got != want {
			t.Errorf("svgDocRef(%q) = %q, want %q", u, got, want)
		}
	}
}

// TestSVGSigStylesByValue checks that inline SVG signatures hash the
// styles of the SVG's elements by value: a page that renders an icon
// again with identical new nodes (YouTube does, every few frames) gives
// them new style objects with the same values; the icon must keep its
// pixels.
func TestSVGSigStylesByValue(t *testing.T) {
	vp := Viewport{W: 400, H: 300, DPR: 1}
	doc := html.ParseString(svgSpritePage, html.ParseOptions{})
	r := style.NewResolver(doc)
	r.SetMedia(css.MediaEnv{Width: vp.W, Height: vp.H, DPR: 1})
	doc.AddObserver(r.NoteMutation)
	tr := Layout(doc, r, resource.Null{}, vp)
	cur := tr
	doc.AddObserver(func(rec dom.MutationRecord) { cur.NoteMutation(rec) })
	sigs := func(tr *Tree) []uint64 {
		var out []uint64
		for _, v := range tr.VolatileItems() {
			out = append(out, v.Sig)
		}
		return out
	}
	c := doc.GetElementByID("c")
	pl := c.FirstChild
	before, s0 := r.Style(pl), sigs(tr)
	npl := pl.Clone(true)
	if err := c.ReplaceChild(npl, pl); err != nil {
		t.Fatal(err)
	}
	ntr := Relayout(tr, doc, r, resource.Null{}, vp)
	if r.Style(npl) == before {
		t.Fatal("the new polyline shares the old style object: the test does not exercise new styles")
	}
	if s1 := sigs(ntr); !reflect.DeepEqual(s0, s1) {
		t.Errorf("signatures changed with equal content: %v -> %v", s0, s1)
	}
}

// TestSVGSigEscapedClipReference checks that a clip-path reference with a
// percent-escaped id (resolved against the document URL, with a different
// base URL) is followed as the renderer resolves it. Adapted from a
// reproduction written by Codex (GPT-6.1 Sol).
func TestSVGSigEscapedClipReference(t *testing.T) {
	doc := html.ParseString(`<!doctype html><base href="https://example.test/base"><style>.cl{clip-path:url(https://example.test/page#%63p)}</style><svg style="display:none"><defs><clipPath id="cp"><rect id="cr" width="5" height="5"/></clipPath></defs></svg><svg id="icon" width="40" height="40"><g class="cl"><rect width="40" height="40" fill="red"/></g></svg>`, html.ParseOptions{})
	doc.URL = "https://example.test/page"
	r := style.NewResolver(doc)
	vp := Viewport{W: 400, H: 300, DPR: 1}
	r.SetMedia(css.MediaEnv{Width: 400, Height: 300, DPR: 1})
	doc.AddObserver(r.NoteMutation)
	tr := Layout(doc, r, resource.Null{}, vp)
	cur := tr
	doc.AddObserver(func(rec dom.MutationRecord) { cur.NoteMutation(rec) })
	vs := tr.VolatileItems()
	if len(vs) == 0 {
		t.Fatal("no volatile items")
	}
	sig := vs[0].Sig
	doc.GetElementByID("cr").SetAttribute("width", "30")
	next := Relayout(tr, doc, r, resource.Null{}, vp)
	if got := next.VolatileItems()[0].Sig; sig != 0 && got == sig {
		t.Errorf("clip geometry changed but the signature stayed %x", got)
	}
}
