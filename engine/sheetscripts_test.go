package engine

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sheetScriptServer serves pages for the script-blocking style sheet
// tests: /page?<name> is pages[name]; a .css path with ?slow answers after
// a while, with ?hang only when the test ends, with ?gone never succeeds.
func sheetScriptServer(t *testing.T, pages map[string]string) *httptest.Server {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.RawQuery
		if strings.HasSuffix(r.URL.Path, ".js") {
			if q == "hang" {
				select {
				case <-release:
				case <-r.Context().Done():
				}
			}
			w.Header().Set("Content-Type", "text/javascript")
			w.Write([]byte(`report('` + strings.Trim(r.URL.Path, "/.js") + `')`))
			return
		}
		if !strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<!doctype html><head><script>
function report(n) { console.log(n + ' ' + getComputedStyle(document.documentElement).color) }
document.addEventListener('DOMContentLoaded', () => report('dcl'))
</script>` + pages[q]))
			return
		}
		switch q {
		case "slow":
			time.Sleep(400 * time.Millisecond)
		case "hang":
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case "late":
			time.Sleep(900 * time.Millisecond)
		case "gone":
			time.Sleep(200 * time.Millisecond)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/css")
		switch r.URL.Path {
		case "/import-slow.css":
			w.Write([]byte(`@import "color.css?slow";`))
		case "/import-hang.css":
			w.Write([]byte(`@import "color.css?hang";`))
		default:
			w.Write([]byte("html { color: rgb(1, 2, 3) }"))
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	return srv
}

func sheetScriptRun(t *testing.T, url string, want int) string {
	t.Helper()
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(url)
	tp.waitFor(url, func(*Doc) bool { return len(tp.logs.get("log ")) >= want })
	var got []string
	for _, l := range tp.logs.get("log ") {
		got = append(got, strings.NewReplacer("rgb(1, 2, 3)", "styled", "rgb(0, 0, 0)", "plain").Replace(l))
	}
	return strings.Join(got, ", ")
}

func setSheetBlockTimeout(t *testing.T, d time.Duration) {
	old := sheetBlockTimeout
	sheetBlockTimeout = d
	t.Cleanup(func() { sheetBlockTimeout = old })
}

// Deferred and module scripts wait for script-blocking style sheets, in
// order and before DOMContentLoaded; so do parser-blocking scripts for
// the sheets a <link> or a <style> @imports.
func TestScriptsWaitForSheets(t *testing.T) {
	deferred := `<script defer src="/a.js"></script><script type=module>report('b')</script>` +
		`<script type=module src="/c.js"></script><script defer src="/d.js"></script>`
	pages := map[string]string{
		"defer":        `<link rel=stylesheet href="/color.css?slow">` + deferred,
		"deferimport":  `<link rel=stylesheet href="/import-slow.css">` + deferred,
		"deferstyle":   `<style>@import "/color.css?slow";</style>` + deferred,
		"after":        deferred + `<link rel=stylesheet href="/color.css?slow">`,
		"importinline": `<link rel=stylesheet href="/import-slow.css"><script>report('a')</script>`,
		"importsrc":    `<link rel=stylesheet href="/import-slow.css"><script src="/a.js"></script>`,
		"style":        `<style>@import "/color.css?slow";</style><script>report('a')</script>`,
		"nested":       `<style>@import "/import-slow.css";</style><script>report('a')</script>`,
	}
	all := "a styled, b styled, c styled, d styled, dcl styled"
	want := map[string]string{
		"defer": all, "deferimport": all, "deferstyle": all, "after": all,
		"importinline": "a styled, dcl styled", "importsrc": "a styled, dcl styled",
		"style": "a styled, dcl styled", "nested": "a styled, dcl styled",
	}
	srv := sheetScriptServer(t, pages)
	for name, w := range want {
		if got := sheetScriptRun(t, srv.URL+"/page?"+name, strings.Count(w, ",")+1); got != w {
			t.Errorf("%s: %s, want %s", name, got, w)
		}
	}
}

// Sheets that do not block scripts, fail, or are removed do not hold
// deferred scripts back; async scripts never wait.
func TestScriptsNotHeldBySheets(t *testing.T) {
	setSheetBlockTimeout(t, time.Hour)
	a := `<script defer src="/a.js"></script>`
	pages := map[string]string{
		"print":       `<link rel=stylesheet href="/color.css?hang" media=print>` + a,
		"disabled":    `<link rel=stylesheet href="/color.css?hang" disabled>` + a,
		"alternate":   `<link rel="alternate stylesheet" href="/color.css?hang" title=x>` + a,
		"importmedia": `<style>@import "/color.css?hang" print;</style>` + a,
		"inserted": `<script>var l = document.createElement('link'); l.rel = 'stylesheet'; l.href = '/color.css?hang'
document.head.appendChild(l)</script>` + a,
		"insertedstyle": `<script>var s = document.createElement('style'); s.textContent = '@import "/color.css?hang";'
document.head.appendChild(s)</script>` + a,
		"gone":       `<link rel=stylesheet href="/color.css?gone">` + a,
		"importgone": `<style>@import "/color.css?gone";</style>` + a,
		"removed": `<link id=l rel=stylesheet href="/color.css?hang"><script async src="data:text/javascript,setTimeout(() => l.remove(), 200)"></script>` +
			a,
		"importremoved": `<link id=l rel=stylesheet href="/import-hang.css"><script async src="data:text/javascript,setTimeout(() => l.remove(), 200)"></script>` +
			a,
		"shadow": `<div><template shadowrootmode=open><style>@import "/color.css?hang";</style></template></div>` + a,
		"async":  `<link rel=stylesheet href="/color.css?hang"><script async src="/a.js"></script>`,
	}
	srv := sheetScriptServer(t, pages)
	for name := range pages {
		want := "a plain, dcl plain"
		if name == "async" {
			want = "dcl plain, a plain"
		}
		got := sheetScriptRun(t, srv.URL+"/page?"+name, 2)
		if got != want && !(name == "async" && got == "a plain, dcl plain") {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// A sheet that never answers holds scripts back for sheetBlockTimeout only.
func TestScriptsSheetTimeout(t *testing.T) {
	setSheetBlockTimeout(t, 500*time.Millisecond)
	pages := map[string]string{
		"defer":  `<link rel=stylesheet href="/color.css?hang"><script defer src="/a.js"></script><script defer src="/b.js"></script>`,
		"import": `<style>@import "/color.css?hang";</style><script>report('a')</script><script defer src="/b.js"></script>`,
	}
	srv := sheetScriptServer(t, pages)
	for name := range pages {
		start := time.Now()
		if got, want := sheetScriptRun(t, srv.URL+"/page?"+name, 3), "a plain, b plain, dcl plain"; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		if d := time.Since(start); d < 500*time.Millisecond {
			t.Errorf("%s: did not wait (%v)", name, d)
		}
	}
}

// Stop ends the wait of the deferred scripts: the fetched ones run and
// DOMContentLoaded fires.
func TestScriptsSheetStop(t *testing.T) {
	setSheetBlockTimeout(t, time.Hour)
	srv := sheetScriptServer(t, map[string]string{
		"p": `<link rel=stylesheet href="/color.css?hang"><script defer src="/a.js"></script>`,
	})
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(srv.URL + "/page?p")
	tp.waitFor("deferred scripts held", func(d *Doc) bool {
		return d.ds.sheetWait && len(d.ds.deferred) == 1 && d.ds.deferred[0].fut.ready()
	})
	tp.Stop()
	tp.waitFor("script and DOMContentLoaded", func(*Doc) bool { return len(tp.logs.get("log ")) >= 2 })
}

// Stop while the document is still arriving ends its loading: content
// written later brings no DOMContentLoaded and leaves readyState alone.
func TestScriptsReplacedAfterStop(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<!doctype html><script>
document.addEventListener('DOMContentLoaded', () => console.log('dcl'))
let i = setInterval(() => {
if (document.readyState != 'complete') return
clearInterval(i)
document.write('<body>written'); document.close()
setTimeout(() => console.log('end ' + document.readyState + ' ' + document.body.textContent), 100)
}, 20)
console.log('start')</script>` + strings.Repeat("<p>text</p>\n", 5000)))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(srv.URL)
	logged := func(s string) func(*Doc) bool {
		return func(*Doc) bool { return strings.Contains(strings.Join(tp.logs.get("log "), ","), s) }
	}
	tp.waitFor("start", logged("start"))
	tp.Stop()
	tp.waitFor("end", logged("end "))
	if got, want := strings.Join(tp.logs.get("log "), ", "), "start, end complete written"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// A sheet that the load event of an earlier one removes or disables no
// longer holds the parser's script.
func TestScriptsSheetGoneWhileWaiting(t *testing.T) {
	setSheetBlockTimeout(t, time.Hour)
	page := func(change string) string {
		return `<link rel=stylesheet href="/color.css?slow" onload="` + change + `">` +
			`<link id=b rel=stylesheet href="/color.css?hang"><script>report('a')</script>`
	}
	srv := sheetScriptServer(t, map[string]string{
		"removed":  page("b.remove()"),
		"disabled": page("b.disabled = true"),
	})
	for _, name := range []string{"removed", "disabled"} {
		t.Run(name, func(t *testing.T) {
			if got, want := sheetScriptRun(t, srv.URL+"/page?"+name, 2), "a styled, dcl styled"; got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
}

// A <style> whose media does not match does not block for its @imports.
func TestScriptsStyleMedia(t *testing.T) {
	setSheetBlockTimeout(t, time.Hour)
	style := `<style media=print>@import "/color.css?hang";</style>`
	srv := sheetScriptServer(t, map[string]string{
		"defer":  style + `<script defer src="/a.js"></script>`,
		"inline": style + `<script>report('a')</script>`,
	})
	for _, name := range []string{"defer", "inline"} {
		if got, want := sheetScriptRun(t, srv.URL+"/page?"+name, 2), "a plain, dcl plain"; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// The work to find the blocking sheets before each script does not grow
// with the number of <style> elements and @imports already dealt with.
func TestScriptsSheetWork(t *testing.T) {
	const n = 200
	srv := sheetScriptServer(t, map[string]string{
		"p": strings.Repeat(`<style>@import 'data:text/css,';</style><script>1</script>`, n) + `<script>report('a')</script>`,
	})
	tp := newWebPage(t)
	defer tp.Close()
	tp.load(srv.URL + "/page?p")
	var work int
	tp.do(func(d *Doc) { work = d.ds.sheetWork })
	if work > 8*n {
		t.Errorf("%d sheets and elements examined for %d <style>+<script> pairs", work, n)
	}
}

// Nor does the work after each sheet that arrives grow with the number of
// sheets, whether the one still awaited comes first or last.
func TestScriptsSheetArrivalWork(t *testing.T) {
	const n = 2000
	setSheetBlockTimeout(t, time.Hour)
	hang := `<link rel=stylesheet href="/color.css?hang">`
	deferred := `<script defer src="/a.js"></script>`
	srv := sheetScriptServer(t, map[string]string{
		"first": hang + `<style>` + strings.Repeat(`@import 'data:text/css,';`, n) + `</style>` + deferred,
		"last":  hang + deferred,
	})
	check := func(name string, d *Doc) {
		if !d.ds.sheetWait {
			t.Errorf("%s: the deferred script does not wait", name)
		}
		if d.ds.sheetWork > 8*n {
			t.Errorf("%s: %d sheets examined for %d @imports", name, d.ds.sheetWork, n)
		}
	}
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(srv.URL + "/page?first")
	tp.waitFor("first", func(d *Doc) bool {
		applied := 0
		for _, sl := range d.ds.imports {
			if sl.applied {
				applied++
			}
		}
		return applied == n
	})
	tp.do(func(d *Doc) { check("first", d) })

	// the other order, with loads that end one by one during the wait
	last := newWebPage(t)
	defer last.Close()
	last.Navigate(srv.URL + "/page?last")
	last.waitFor("last", func(d *Doc) bool { return d.ds.sheetWait })
	last.do(func(d *Doc) {
		loads := make([]*sheetLoad, n)
		for i := range loads {
			loads[i] = &sheetLoad{}
		}
		d.ds.blocking = append(loads[:n:n], d.ds.blocking...)
		for _, sl := range loads {
			sl.applied = true
			d.ds.sheetDone()
			d.ds.sheetsSettled()
		}
		check("last", d)
	})
}

// Nor does each <style> element whose text changes go through all of them.
func TestScriptsStyleChangeWork(t *testing.T) {
	const n = 300
	setSheetBlockTimeout(t, time.Hour)
	srv := sheetScriptServer(t, map[string]string{
		"p": `<style>` + strings.Repeat(`@import '/color.css?hang';`, n) + `</style>` +
			strings.Repeat("<!--x-->", parseChunk/8) + strings.Repeat(`<style>p{}</style>`, n) +
			`<script defer src="data:text/javascript,1"></script>`,
	})
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(srv.URL + "/page?p")
	tp.waitFor("the wait", func(d *Doc) bool { return d.ds.sheetWait })
	tp.do(func(d *Doc) {
		if len(d.ds.blocking) != n {
			t.Errorf("%d sheets pending, want %d", len(d.ds.blocking), n)
		}
		if d.ds.sheetWork > 8*n {
			t.Errorf("%d sheets and elements examined for %d @imports and %d <style>", d.ds.sheetWork, n, n)
		}
	})
}

// What a sheet @imports that arrives after it was given up on does not
// block scripts.
func TestScriptsSheetGivenUpImports(t *testing.T) {
	setSheetBlockTimeout(t, 300*time.Millisecond)
	srv := sheetScriptServer(t, map[string]string{
		"p": `<style>@import "/import-hang.css?late";</style><script>report('a')</script><script defer src="/a.js?hang"></script>`,
	})
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(srv.URL + "/page?p")
	tp.waitFor("the inner @import", func(d *Doc) bool { return len(d.ds.imports) == 2 })
	tp.do(func(d *Doc) {
		for _, sl := range d.ds.imports {
			if sl.depth == 2 && sl.scriptBlock {
				t.Error("the @import of a sheet given up on blocks scripts")
			}
		}
	})
}

// Which <style> texts are parsed early for their @imports; the keyword
// may be escaped.
func TestMayImport(t *testing.T) {
	for text, want := range map[string]bool{
		`@import "a"`: true, `p{} @IMPORT "a"`: true, `@\69mport "a"`: true, `@i\6dport "a"`: true,
		`@im\70ort "a"`: true, `@impor\74 "a"`: true, `@media x{} @import "a"`: true,
		``: false, `@`: false, `@impor`: false, `@media print { p { color: red } }`: false, `p { content: "\69" }`: false,
	} {
		if got := mayImport(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// A sheet that has used up the wait of one script does not hold the next
// ones, nor do the sheets it @imports.
func TestScriptsSheetGivenUp(t *testing.T) {
	// (a second wait would take 2*limit: the bound leaves the rest for
	// page setup on a slow machine)
	const limit = time.Second
	setSheetBlockTimeout(t, limit)
	scripts := strings.Repeat(`<script>report('a')</script>`, 6)
	srv := sheetScriptServer(t, map[string]string{
		"import": `<style>@import "/color.css?hang";</style>` + scripts,
		"link":   `<link rel=stylesheet href="/color.css?hang">` + scripts,
		"defer":  `<link rel=stylesheet href="/import-hang.css"><script>report('a')</script><script defer src="/a.js"></script>`,
	})
	for name, logs := range map[string]int{"import": 7, "link": 7, "defer": 3} {
		start := time.Now()
		sheetScriptRun(t, srv.URL+"/page?"+name, logs)
		if d := time.Since(start); d < limit || d > limit*19/10 {
			t.Errorf("%s: scripts took %v, want one wait of %v", name, d, limit)
		}
	}
}

// A <style> whose text was replaced, or whose sheet was disabled, no
// longer blocks for the @imports it had.
func TestScriptsStyleReplacedOrDisabled(t *testing.T) {
	setSheetBlockTimeout(t, time.Hour)
	page := func(change string) string {
		return `<style id=s>@import "/color.css?hang";</style><script async src="data:text/javascript,setTimeout(() => { ` +
			change + ` }, 200)"></script><script defer src="/a.js"></script>`
	}
	srv := sheetScriptServer(t, map[string]string{
		"replaced":      page(`s.textContent = ''`),
		"edited":        page(`s.firstChild.data = 'p {}'`),
		"disabledsheet": page(`s.sheet.disabled = true`),
		"removed":       page(`s.remove()`),
	})
	for _, name := range []string{"replaced", "edited", "disabledsheet", "removed"} {
		t.Run(name, func(t *testing.T) {
			if got, want := sheetScriptRun(t, srv.URL+"/page?"+name, 2), "a plain, dcl plain"; got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
}

// However many sheet loads end or elements go away before it runs, one
// task resumes the deferred scripts.
func TestScriptsSheetResumeOnce(t *testing.T) {
	tp := newWebPage(t)
	defer tp.Close()
	srv := sheetScriptServer(t, map[string]string{"p": ""})
	tp.load(srv.URL + "/page?p")
	var queued int
	tp.do(func(d *Doc) {
		count := func() int {
			tp.mu.Lock()
			defer tp.mu.Unlock()
			return tp.queue.perSource["networking"]
		}
		before := count()
		d.ds.sheetWait = true
		for range 100 {
			d.ds.sheetsSettled()
		}
		queued = count() - before
	})
	if queued != 1 {
		t.Errorf("%d tasks queued, want 1", queued)
	}
}

// document.open() before DOMContentLoaded replaces the document: the
// deferred scripts of the replaced one never run, whatever they waited
// for, and DOMContentLoaded and load follow document.close() once.
func TestScriptsReplacedDocument(t *testing.T) {
	setSheetBlockTimeout(t, 500*time.Millisecond)
	write := `<script>addEventListener('load', () => console.log('load'))
setTimeout(() => { document.write('<body>written'); document.close(); console.log('closed ' + document.body.textContent) }, 100)</script>`
	a := `<script defer src="/a.js"></script>`
	pages := map[string]string{
		"link":   write + `<link rel=stylesheet href="/color.css?hang">` + a,
		"import": write + `<style>@import "/color.css?slow";</style>` + a,
		"fetch":  write + `<script defer src="/a.js?hang"></script>`,
		"module": write + `<script type=module src="/a.js?hang"></script>`,
		"deferred": `<script>addEventListener('load', () => console.log('load'))</script>` +
			`<script defer src="data:text/javascript,document.open(); document.write('<body>written'); document.close(); console.log('closed ' + document.body.textContent)"></script>` + a,
	}
	srv := sheetScriptServer(t, pages)
	for name := range pages {
		tp := newWebPage(t)
		tp.Navigate(srv.URL + "/page?" + name)
		tp.waitFor(name, func(d *Doc) bool { return d.ds.loadFired && len(tp.logs.get("log ")) >= 3 })
		time.Sleep(700 * time.Millisecond) // the wait of the replaced document ends
		got := strings.Join(tp.logs.get("log "), ", ")
		if want := "closed written, dcl rgb(0, 0, 0), load"; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		tp.Close()
	}
}

// Without document.close() the new content is still loading: no
// DOMContentLoaded, not even when the replaced document's wait ends.
func TestScriptsReplacedDocumentLeftOpen(t *testing.T) {
	setSheetBlockTimeout(t, 300*time.Millisecond)
	srv := sheetScriptServer(t, map[string]string{
		"p": `<script>
setTimeout(() => { document.write('<body>written'); console.log('open') }, 100)</script><link rel=stylesheet href="/color.css?hang"><script defer src="/a.js"></script>`,
	})
	tp := newWebPage(t)
	defer tp.Close()
	tp.Navigate(srv.URL + "/page?p")
	tp.waitFor("open", func(*Doc) bool { return len(tp.logs.get("log ")) > 0 })
	time.Sleep(700 * time.Millisecond)
	if got := strings.Join(tp.logs.get("log "), ", "); got != "open" {
		t.Errorf("logs: %s, want open", got)
	}
}

// The list of pending script-blocking sheets does not grow with the href
// changes of a <link>, and holds nothing once no script can wait.
func TestScriptsSheetListBounded(t *testing.T) {
	change := `for (let i = 0; i < 200; i++) l.href = '/color.css?v' + i;`
	srv := sheetScriptServer(t, map[string]string{
		"parsing": `<link id=l rel=stylesheet href="/color.css"><script>` + change + ` console.log('done ' + 1)</script><script defer src="/a.js?hang"></script>`,
		"loaded": `<link id=l rel=stylesheet href="/color.css"><script>
addEventListener('load', () => { ` + change + ` console.log('done') })</script>`,
	})
	for name, max := range map[string]int{"parsing": 2, "loaded": 0} {
		tp := newWebPage(t)
		tp.Navigate(srv.URL + "/page?" + name)
		tp.waitFor(name, func(*Doc) bool {
			return strings.Contains(strings.Join(tp.logs.get("log "), ","), "done")
		})
		tp.do(func(d *Doc) {
			if n := len(d.ds.blocking); n > max {
				t.Errorf("%s: %d sheets listed, want at most %d", name, n, max)
			}
		})
		tp.Close()
	}
}

// A pending sheet stops blocking when its <link> loses its URL or its
// media (or a <style>'s media) stops matching (review of #28).
func TestScriptsSheetURLOrMediaChange(t *testing.T) {
	setSheetBlockTimeout(t, time.Hour)
	page := func(change, blocker string) string {
		return `<link rel=stylesheet href="/color.css?slow" onload="` + change + `">` + blocker +
			`<script>report('a')</script><script defer src="/c.js"></script>`
	}
	link := `<link id=b rel=stylesheet href="/color.css?hang">`
	style := `<style id=b>@import "/color.css?hang";</style>`
	srv := sheetScriptServer(t, map[string]string{
		"nohref":     page("b.removeAttribute('href')", link),
		"emptyhref":  page("b.setAttribute('href', ' ')", link),
		"badhref":    page("b.setAttribute('href', 'http://[')", link),
		"linkmedia":  page("b.media = 'print'", link),
		"stylemedia": page("b.media = 'print'", style),
	})
	for _, name := range []string{"nohref", "emptyhref", "badhref", "linkmedia", "stylemedia"} {
		t.Run(name, func(t *testing.T) {
			if got, want := sheetScriptRun(t, srv.URL+"/page?"+name, 3), "a styled, c styled, dcl styled"; got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
}
