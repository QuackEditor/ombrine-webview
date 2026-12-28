package layout

import (
	"fmt"
	"testing"
)

// text-overflow: ellipsis keeps or drops a letter together with its
// combining marks, in both directions (found by review: a kept base lost
// its acute, and with it the cluster's letter-spacing).
func TestEllipsisKeepsWholeClusters(t *testing.T) {
	for _, tc := range []struct{ dir, cluster, rest string }{
		{"ltr", "x\u0301", "abcdef"},
		{"rtl", "\u05e9\u05b0", "\u05d0\u05d1\u05d2\u05d3\u05d4\u05d5"},
	} {
		for w := 15; w < 90; w++ {
			p := layoutHTML(t, emphReset+fmt.Sprintf(`<div id=a dir=%s style="width:%dpx;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;letter-spacing:5px"><span>%s</span><span>%s</span></div>`,
				tc.dir, w, tc.cluster, tc.rest), 200, 100)
			for _, fr := range textFrags(p, "a") {
				if fr.gen != "" || len(fr.glyphs) == 0 || int(fr.start) != 0 {
					continue
				}
				n := 0
				for _, g := range fr.glyphs {
					if g.Cluster == fr.glyphs[0].Cluster {
						n++
					}
				}
				if n == 1 && len(fr.glyphs) == 1 {
					t.Errorf("%s width %d: kept %d glyph of the two-glyph cluster %q", tc.dir, w, n, tc.cluster)
				}
			}
		}
	}
}
