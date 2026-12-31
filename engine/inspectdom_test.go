package engine

import (
	"strconv"
	"strings"
	"testing"

	"browser/dom"
	"browser/platform"
)

func TestInspectDOMBrowse(t *testing.T) {
	t.Parallel()
	target := loadPage(t, `<body style="margin:0"><main id="first" style="width:72px;height:20px"><span id="&lt;img&gt;"></span></main>`+
		strings.Repeat("<br>", inspectDOMRows)+`<div id="last" style="width:41px;height:19px"></div>`)
	tp := newInspectPage(t, fakeInspectHost{"t": {page: target.Page}}, "tab=t&view=element")
	waitText(t, tp, "DOM rows", "span#<img>")
	if hasElement(tp, func(n *dom.Node) bool { return n.IsHTMLElement("img") }) || strings.Contains(docText(tp), "div#last") {
		t.Fatal("unescaped or unbounded DOM rows")
	}
	ref := childRef(t, target, "first")
	x0, y0, x1, y1 := nodeBox(tp, named("button", "el", ref), true)
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseMove, X: int((x0 + x1) / 2), Y: int((y0 + y1) / 2)})
	target.waitFor("tree hover", func(d *Doc) bool { return d.ds.inspectMarkRect().W() == 72 })
	tp.SendInput(platform.MouseEvent{Kind: platform.MouseLeave})
	ipAct(tp, formWith("op", "dom"), nil, "row="+strconv.Itoa(inspectDOMRows+1))
	waitText(t, tp, "next rows", "div#last")
	ipAct(tp, formWith("op", "sel"), nil, "el="+childRef(t, target, "last"))
	waitText(t, tp, "selected element", "41 × 19")
	ipAct(tp, formWith("op", "dom"), nil, "")
	waitText(t, tp, "return to second page", "Previous")
	ipAct(tp, formWith("op", "dom"), nil, "row=1")
	waitText(t, tp, "first rows", "main#first")
	target.Eval(`document.getElementById("first").id="changed"`)
	tp.do(func(d *Doc) { d.ds.inspectSnapshot(false) })
	waitText(t, tp, "updated label", "main#changed")
}

func TestInspectDOMBounds(t *testing.T) {
	t.Parallel()
	target := loadPage(t, "<body><section>text<!--comment--><i></i></section><b></b>"+strings.Repeat("<!---->", inspectDOMWalk)+"<em></em>")
	target.do(func(d *Doc) {
		v := inspectDOM(d, "", nil)
		n := len(v.Rows)
		if !v.Limited || v.Next != 0 || n < 2 || v.Rows[n-2].Label != "i" || v.Rows[n-2].Depth != 3 ||
			v.Rows[n-1].Label != "b" || v.Rows[n-1].Depth != 2 {
			t.Errorf("unexpected tree: %+v", v)
		}
	})
}

func TestInspectDOMBranches(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(map[bool]string{true: "sandbox", false: "local"}[remote], func(t *testing.T) {
			t.Parallel()
			target := loadPage(t, `<main id="container"><div id="host"><i id="light"></i></div><iframe id="frame" srcdoc="<button id='inside' title='frame detail'>child</button>"></iframe></main><p id="after"></p>
 <script>
 const root=document.getElementById('host').attachShadow({mode:'closed'});
 root.innerHTML='<section id="shadow"><slot></slot><div id="nested"></div></section>';
 root.querySelector('#nested').attachShadow({mode:'open'}).innerHTML='<b id="deep" title="shadow detail">target</b>'
 </script>`)
			var host, container, frame, deep, inside string
			target.waitFor("shadow and frame documents", func(d *Doc) bool {
				doc := d.Document()
				h, f := doc.GetElementByID("host"), doc.GetElementByID("frame")
				sub := inspectFrame(d.ds, f)
				if h == nil || h.ShadowRoot() == nil || sub == nil || sub.doc.GetElementByID("inside") == nil {
					return false
				}
				nested := h.ShadowRoot().GetElementByID("nested")
				if nested == nil || nested.ShadowRoot() == nil {
					return false
				}
				host, container, frame = d.AgentRef(h), d.AgentRef(doc.GetElementByID("container")), d.AgentRef(f)
				deep, inside = d.AgentRef(nested.ShadowRoot().GetElementByID("deep")), d.AgentRef(sub.doc.GetElementByID("inside"))
				return deep != ""
			})
			var inspector InspectHost = fakeInspectHost{"t": {page: target.Page}}
			prefix := ""
			if remote {
				r := &testRemoteDOM{&fakeInspect{}, target.Page, 42}
				inspector, prefix = r, domPrefix(r)
			}
			tp := newTestPage(t, false, func(c *Config) { c.Inspect = inspector })
			// An existing inspector can retain its original Console URL when
			// the target switches from an internal page to a tab process.
			if remote {
				tp.load("about:inspect?tab=t")
			} else {
				tp.load("about:inspect?tab=t&view=element")
			}
			waitText(t, tp, "nested shadow", "#shadow-root (open) › b#deep")
			text := docText(tp)
			if !strings.Contains(text, "#shadow-root (closed) › section#shadow") || !strings.Contains(text, "#document › html") || strings.Count(text, "i#light") != 1 || !strings.Contains(text, "button#inside") {
				t.Fatalf("missing or duplicate descendants: %s", text)
			}
			toggle := func(ref, absent string) {
				t.Helper()
				ipAct(tp, formWith("op", "sel"), nil, "branch="+prefix+ref)
				tp.waitFor("collapsed "+ref, func(d *Doc) bool { return !strings.Contains(d.Document().Body().TextContent(), absent) })
			}
			toggle(host, "b#deep")
			toggle(container, "iframe#frame")
			ipAct(tp, formWith("op", "sel"), nil, "branch="+prefix+container)
			waitText(t, tp, "reopened parent", "button#inside")
			if strings.Contains(docText(tp), "b#deep") {
				t.Fatal("child fold was lost")
			}
			toggle(frame, "button#inside")
			ipAct(tp, formWith("op", "sel"), nil, "branch="+prefix+frame)
			waitText(t, tp, "reopened frame", "button#inside")
			ipAct(tp, formWith("op", "sel"), nil, "el="+prefix+inside)
			waitText(t, tp, "frame selection", "frame detail")
			ipAct(tp, formWith("op", "dom"), nil, "")
			waitText(t, tp, "restored tree", "p#after")
			if strings.Contains(docText(tp), "b#deep") {
				t.Fatal("selection lost fold")
			}
			ipAct(tp, formWith("op", "sel"), nil, "branch="+prefix+host)
			waitText(t, tp, "reopened host", "b#deep")
			ipAct(tp, formWith("op", "sel"), nil, "el="+prefix+deep)
			waitText(t, tp, "shadow selection", "shadow detail")
		})
	}
}
