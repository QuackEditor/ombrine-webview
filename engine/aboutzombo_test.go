package engine

import (
	"strings"
	"testing"

	htmlp "browser/html"
	"browser/internal/i18n"
)

// about:zombo renders its spinning rings and lines with no script and no
// network URL, in the internal pages' opaque, scriptless setting; the
// rings stop under prefers-reduced-motion.
func TestAboutZombo(t *testing.T) {
	old := i18n.Current()
	t.Cleanup(func() { i18n.SetLanguage(old) })
	i18n.SetLanguage(i18n.English)
	tp := newTestPage(t, false)
	tp.load("about:zombo")
	var serialized, main string
	var scripts, rings int
	var scripting, opaque bool
	tp.do(func(d *Doc) {
		doc := d.Document()
		serialized = htmlp.Serialize(&doc.Node)
		if m, _ := doc.QuerySelector("main.zombo"); m != nil {
			main = htmlp.Serialize(m)
		}
		scripts = len(doc.GetElementsByTagName("script"))
		all, _ := doc.QuerySelectorAll(".ring")
		rings = len(all)
		scripting, opaque = d.ds.scripting, d.ds.opaque
	})
	if scripts != 0 || scripting || !opaque {
		t.Fatalf("scripts %d, scripting %v, opaque %v", scripts, scripting, opaque)
	}
	if rings != 4 {
		t.Errorf("%d rings", rings)
	}
	for _, want := range []string{"Hello, internet friends.", "You can do anything in Ombrine.", "The only limit is yourself.", "zombo.com", "xkcd 3338"} {
		if !strings.Contains(main, want) {
			t.Errorf("about:zombo lacks %q", want)
		}
	}
	if !strings.Contains(serialized, "@keyframes zombo-spin") {
		t.Error("no ring animation")
	}
	// its own content links nowhere (the header is every internal page's)
	if strings.Contains(main, "http://") || strings.Contains(main, "https://") || strings.Contains(main, "<a ") {
		t.Errorf("about:zombo links somewhere: %s", main)
	}
	anim := func(d *Doc) string {
		r, _ := d.Document().QuerySelector(".ring.r1")
		if r == nil {
			return "?"
		}
		if cs := d.ds.res.Style(r); cs != nil && len(cs.AnimationName) > 0 {
			return cs.AnimationName[0]
		}
		return ""
	}
	var a string
	tp.do(func(d *Doc) { a = anim(d) })
	if a != "zombo-spin" {
		t.Errorf("animation %q", a)
	}
	tp.SetMediaPrefs(MediaPrefs{ReducedMotion: true})
	tp.waitFor("the rings stopped", func(d *Doc) bool { a := anim(d); return a == "" || a == "none" })
}

// In text mode the rings are ASCII art.
func TestAboutZomboText(t *testing.T) {
	tp := newTestPage(t, false, func(c *Config) { c.TextMode = true })
	tp.load("about:zombo")
	var pre string
	tp.do(func(d *Doc) {
		if e, _ := d.Document().QuerySelector("pre.ascii"); e != nil {
			pre = e.TextContent()
		}
	})
	if !strings.Contains(pre, "o") || !strings.Contains(pre, "~") {
		t.Errorf("text mode art %q", pre)
	}
}
