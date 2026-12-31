package engine

import (
	"image"
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"browser/dom"
	"browser/gfx"
	"browser/internal/geom"
	"browser/layout"
	"browser/platform"
)

// MaxVideoLayers is the maximum number of active hardware video layers
// allowed per tab (bounds SurfaceView count and codec resources).
const MaxVideoLayers = platform.MaxVideoLayers

// VideoLayer describes one hardware-composited <video> element in
// page-viewport device pixels.
type VideoLayer = platform.VideoLayer

// compVideoLayer is a VideoLayer snapshot held by a compositor commit
// so compositor-threaded scrolling moves scrolling video layers in step
// with the page.
type compVideoLayer struct {
	layer      VideoLayer
	inViewport bool            // fixed/sticky: stays put during root scroll
	scrollClip image.Rectangle // moves with the video before viewport clipping
	fixedClip  image.Rectangle // includes the viewport
}

type hwMediaWindow interface {
	VideoHardwareEligible(n *dom.Node) (eligible, playing bool, reason string)
	SetVideoHardwareLayer(n *dom.Node, layerID uint32)
	VideoHardwareLayerActive(n *dom.Node) (uint32, bool)
}

var nextVideoLayerID atomic.Uint32

func allocVideoLayerID() uint32 {
	for {
		if id := nextVideoLayerID.Add(1); id != 0 {
			return id
		}
	}
}

type pageVideoLayers struct {
	// loop goroutine only
	doc      *docState
	nodeIDs  map[*dom.Node]uint32
	active   map[*dom.Node]bool
	holes    []layout.VideoLayerCandidate // active clears in paint order
	comm     []compVideoLayer
	candTree *layout.Tree
	candGen  int
	noVideo  bool

	// guarded by mu (loop and compositor goroutines)
	mu   sync.Mutex
	last []VideoLayer
}

func (ds *docState) hwMediaWin() hwMediaWindow {
	if ds == nil || ds.unloaded || ds.parent != nil {
		return nil
	}
	hw, _ := ds.win.(hwMediaWindow)
	return hw
}

// updateVideoLayers reconciles eligible <video> elements of the top-level
// document against hardware video layers (up to MaxVideoLayers) and
// notifies Config.OnVideoLayers when geometry or membership changes.
func (p *Page) updateVideoLayers(ds *docState, tree *layout.Tree) {
	if p.cfg.OnVideoLayers == nil {
		return
	}
	vl := &p.vlayers
	if p.hidden || ds == nil || ds.unloaded || tree == nil {
		p.clearVideoLayers()
		return
	}
	if p.tabCaptured() {
		// getDisplayMedia of this tab captures the page's own frames
		// (tabcapture.go): hardware video would be a hole there, so the
		// videos paint in software while the capture runs.
		p.clearVideoLayers()
		return
	}
	if vl.doc != ds {
		p.clearVideoLayers()
		vl.doc = ds
	}
	hw := ds.hwMediaWin()
	if hw == nil {
		p.clearVideoLayers()
		return
	}
	if vl.noVideo && vl.candTree == tree && vl.candGen == tree.DisplayGen() && len(vl.nodeIDs) == 0 {
		return
	}
	cands := tree.VideoLayerCandidates(p.dpr, ds.scrollX, ds.scrollY, p.devW, p.devH)
	vl.candTree, vl.candGen, vl.noVideo = tree, tree.DisplayGen(), len(cands) == 0
	if len(cands) == 0 && len(vl.nodeIDs) == 0 {
		return
	}

	type picked struct {
		c       layout.VideoLayerCandidate
		playing bool
		order   int
	}
	var eligible []picked
	for i, c := range cands {
		if !c.Eligible {
			continue
		}
		ok, playing, _ := hw.VideoHardwareEligible(c.Node)
		if !ok {
			continue
		}
		eligible = append(eligible, picked{c: c, playing: playing, order: i})
	}

	// Prioritize visible playing videos, then visible paused, then offscreen
	// playing (keeps decoder alive during temporary scroll-away), capping at
	// MaxVideoLayers per tab.
	score := func(pk picked) int {
		s := 0
		if pk.c.Visible {
			s += 4
		}
		if pk.playing {
			s += 2
		}
		if vl.nodeIDs[pk.c.Node] != 0 {
			s += 1
		}
		return s
	}
	slices.SortStableFunc(eligible, func(a, b picked) int {
		if sa, sb := score(a), score(b); sa != sb {
			if sa > sb {
				return -1
			}
			return 1
		}
		return a.order - b.order
	})
	if len(eligible) > MaxVideoLayers {
		eligible = eligible[:MaxVideoLayers]
	}
	// Restore DOM/paint z-order among the selected layers.
	slices.SortFunc(eligible, func(a, b picked) int { return a.order - b.order })

	keep := make(map[*dom.Node]bool, len(eligible))
	for _, pk := range eligible {
		keep[pk.c.Node] = true
	}
	for n := range vl.nodeIDs {
		if !keep[n] {
			hw.SetVideoHardwareLayer(n, 0)
			delete(vl.nodeIDs, n)
		}
	}
	if vl.nodeIDs == nil && len(eligible) > 0 {
		vl.nodeIDs = map[*dom.Node]uint32{}
	}
	vl.holes = nil
	nextActive := map[*dom.Node]bool{}
	layers := make([]VideoLayer, 0, len(eligible))
	comm := make([]compVideoLayer, 0, len(eligible))
	for z, pk := range eligible {
		id := vl.nodeIDs[pk.c.Node]
		if id == 0 {
			id = allocVideoLayerID()
			vl.nodeIDs[pk.c.Node] = id
		}
		hw.SetVideoHardwareLayer(pk.c.Node, id)
		_, active := hw.VideoHardwareLayerActive(pk.c.Node)
		if active {
			nextActive[pk.c.Node] = true
			vl.holes = append(vl.holes, pk.c)
		}
		layer := VideoLayer{
			ID:      id,
			Dst:     pk.c.Dst,
			Clip:    pk.c.Clip,
			Visible: pk.c.Visible,
			Z:       z,
		}
		layers = append(layers, layer)
		comm = append(comm, compVideoLayer{
			layer:      layer,
			inViewport: pk.c.InViewport,
			scrollClip: pk.c.ScrollClip,
			fixedClip:  pk.c.FixedClip,
		})
	}
	p.setActiveVideos(nextActive)
	vl.comm = comm
	p.emitVideoLayers(layers)
}

// Hardware activation and layer eviction can happen on a scroll-only
// frame. Neither viewport cache can reuse pixels or clears from a
// different set of active videos, even when the display list is unchanged.
func (p *Page) setActiveVideos(next map[*dom.Node]bool) {
	if !maps.Equal(p.vlayers.active, next) {
		p.vlLast.valid = false
		p.vpc.invalidate()
	}
	p.vlayers.active = next
}

func (p *Page) clearVideoLayers() {
	vl := &p.vlayers
	if hw := vl.doc.hwMediaWin(); hw != nil {
		for n := range vl.nodeIDs {
			hw.SetVideoHardwareLayer(n, 0)
		}
	}
	vl.doc = nil
	vl.nodeIDs = nil
	p.setActiveVideos(nil)
	vl.holes = nil
	vl.comm = nil
	vl.candTree, vl.candGen, vl.noVideo = nil, 0, false
	p.emitVideoLayers(nil)
}

func (p *Page) emitVideoLayers(layers []VideoLayer) {
	fn := p.cfg.OnVideoLayers
	if fn == nil {
		return
	}
	vl := &p.vlayers
	vl.mu.Lock()
	if slices.Equal(vl.last, layers) {
		vl.mu.Unlock()
		return
	}
	cp := append([]VideoLayer(nil), layers...)
	vl.last = cp
	vl.mu.Unlock()
	fn(cp)
}

// shiftCompVideoLayers translates commit c's video layers to compositor
// scroll offset y (CSS px).
func (c *compCommit) shiftedVideoLayers(y float64) []VideoLayer {
	if len(c.vlayers) == 0 {
		return nil
	}
	dy := -int(math.Round((y - c.paintY) * c.dpr))
	out := make([]VideoLayer, len(c.vlayers))
	for i, cv := range c.vlayers {
		l := cv.layer
		if !cv.inViewport {
			l.Dst = l.Dst.Add(image.Pt(0, dy))
			l.Clip = cv.scrollClip.Add(image.Pt(0, dy)).Intersect(cv.fixedClip)
			l.Visible = !l.Clip.Empty() && !l.Dst.Empty()
		}
		out[i] = l
	}
	return out
}

// videoClear belongs to one viewport capture. With interleaved layers
// index is the paint layer index, otherwise it is the backdrop segment.
type videoClear struct {
	index  int
	region gfx.ClearRegion
}

func (p *Page) captureVideoClears(tree *layout.Tree, base geom.Matrix) []videoClear {
	var out []videoClear
	for _, v := range p.vlayers.holes {
		i := tree.VideoPaintLayer(v)
		if i <= 0 || !v.Visible {
			continue
		}
		if p.tiles.nScroll == 1 {
			i = 0
			for j, s := range tree.ViewportSegments(base) {
				if s.ContainsVideo(v) {
					i = j
					break
				}
			}
		}
		out = append(out, videoClear{i, tree.CaptureVideoClear(v, gfx.NewCanvas(p.frame), base)})
	}
	return out
}

func clearVideos(dst *image.RGBA, clears []videoClear, index int) {
	for _, v := range clears {
		if v.index == index {
			v.region.Clear(dst)
		}
	}
}

// tabCaptured reports whether a getDisplayMedia capture of this tab runs
// (goroutine-safe).
func (p *Page) tabCaptured() bool {
	c := &p.capt
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.sessions {
		if s.surface != "browser" {
			continue
		}
		for i, e := range s.ended {
			if !e && s.kinds[i] == featDisplayCapture {
				return true
			}
		}
	}
	return false
}
