package engine

import (
	"fmt"
	"strings"
	"testing"

	"browser/reader"
)

// TestReaderPageFitsPhone: a reader page on a phone-wide viewport is no
// wider than the viewport, even when the title and the source link in the
// footer are long unbroken strings (a long article URL made the page pan
// sideways on a Pixel 9a).
func TestReaderPageFitsPhone(t *testing.T) {
	t.Parallel()
	long := "https://www.theguardian.com/technology/2026/dec/31/google-ai-free-search-schools-settlement-new-york-parents"
	a := &reader.Article{
		Title:   "The public is winning " + strings.Repeat("x", 60),
		URL:     long,
		Minutes: 4,
	}
	o := reader.DefaultPageOptions()
	o.Size = len(reader.FontSizes) - 1 // the largest text
	page := strings.Replace(a.Page(o), "</body>", `<script>
setTimeout(function () { var d = document.documentElement; console.log('w=' + [innerWidth, d.scrollWidth].join()) }, 50)</script></body>`, 1)
	s := newServer(t, map[string]string{"/r": page})
	tp := newWebPage(t, func(c *Config) { c.Width, c.Height = 412, 900 })
	tp.load(s.URL + "/r")
	tp.waitFor("w", func(d *Doc) bool { return len(tp.logs.get("log w=")) > 0 })
	var inner, scroll int
	if got := tp.logs.get("log w="); len(got) == 0 {
		t.Fatal("no width logged")
	} else if _, err := fmt.Sscanf(got[0], "%d,%d", &inner, &scroll); err != nil || scroll > inner {
		t.Errorf("innerWidth,scrollWidth: %v: the page is wider than the viewport", got)
	}
}
