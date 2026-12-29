package engine

import (
	"bytes"
	htmltemplate "html/template"
	"net/url"

	"browser/internal/i18n"
)

// about:zombo: a hidden easter egg, a nod to zombo.com (1999), where
// anything is possible, opening with a tribute to xkcd 3338 "Internet
// Friends" (2026). Listed nowhere: only those who know type it.
//
// Like the other internal pages it is a fixed html/template without
// scripts, in an opaque origin, with no network requests (the credits
// name their sources as text, not links). The spinning rings are our own:
// concentric CSS circles in the browser's colors, stopped under
// prefers-reduced-motion; text mode shows them in ASCII.

func init() {
	if embeddedBuild {
		return
	}

	channelPages["zombo"] = (*Page).zomboPage
	viewKeys["zombo"] = map[string]bool{}
}

const zomboASCII = "" + // i18n:ignore (ASCII art)
	"     .-~~~~~-.\n" +
	"   .'  .-~-.  '.\n" +
	"  /   /  o  \\   \\\n" +
	"  \\   \\     /   /\n" +
	"   '.  '-~-'  .'\n" +
	"     '-~~~~~-'"

type zomboPageData struct {
	internalData
	TextMode bool
	ASCII    string
}

func (p *Page) zomboPage(q url.Values, ic *ipCtx) string {
	d := zomboPageData{internalData: internalData{Title: i18n.T("aboutzombo.title", "Anything is possible")},
		TextMode: p.cfg.TextMode, ASCII: zomboASCII}
	var buf bytes.Buffer
	if err := zomboTemplates.ExecuteTemplate(&buf, "zombo", d); err != nil {
		return errorPageHTML("about:zombo", err)
	}
	return buf.String()
}

const zomboCSS = `
main.zombo{max-width:640px;margin:40px auto 56px;padding:0 20px;text-align:center}
.rings{position:relative;width:240px;height:240px;margin:0 auto 32px}
.ring{position:absolute;border-radius:50%;border-style:dashed;box-sizing:border-box}
.ring.r1{inset:0;border-width:10px;border-color:#248D91;animation:zombo-spin 6s linear infinite}
.ring.r2{inset:34px;border-width:8px;border-color:#FFB577;animation:zombo-spin-back 4s linear infinite}
.ring.r3{inset:66px;border-width:6px;border-color:#85E6D0;animation:zombo-spin 2.5s linear infinite}
.ring.core{inset:100px;border-style:solid;border-width:0;background:#102B40}
@keyframes zombo-spin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}
@keyframes zombo-spin-back{from{transform:rotate(360deg)}to{transform:rotate(0deg)}}
@media (prefers-reduced-motion: reduce){
.ring.r1,.ring.r2,.ring.r3{animation:none}
}
.zombo p.hello{font-size:15px;letter-spacing:.04em;margin:0 0 14px;color:#248D91}
.zombo p.welcome{font-size:28px;line-height:1.3;font-weight:bold;margin:0 0 12px;color:#102B40}
.zombo p.limit{font-size:20px;line-height:1.4;margin:0 0 36px;color:#202124}
.zombo p.nod{font-size:13px;color:#5f6368;margin:0}
.zombo pre.ascii{font-family:monospace;display:inline-block;text-align:left;margin:0 auto 16px}
@media (prefers-color-scheme: dark){
:root .zombo p.hello{color:#85E6D0}
:root .zombo p.welcome{color:#85E6D0}
:root .zombo p.limit{color:#e8eaed}
:root .zombo p.nod{color:#9aa0a6}
:root .ring.core{background:#e8eaed}
}
`

var zomboTemplates = lazyTemplate(func() *htmltemplate.Template {
	return htmltemplate.Must(htmltemplate.Must(internalTemplates.Clone()).Parse(`
{{define "zombo"}}{{template "head" .}}</header>
<style>` + zomboCSS + `</style>
<main class="zombo">
{{if .TextMode}}<pre class="ascii" role="img" aria-label="{{T "aboutzombo.art_alt" "Rings spinning forever"}}">{{.ASCII}}</pre>
{{else}}<div class="rings" role="img" aria-label="{{T "aboutzombo.art_alt" "Rings spinning forever"}}"><div class="ring r1"></div><div class="ring r2"></div><div class="ring r3"></div><div class="ring core"></div></div>
{{end}}<p class="hello">{{T "aboutzombo.hello" "Hello, internet friends."}}</p>
<p class="welcome">{{T "aboutzombo.welcome" "You can do anything in Ombrine."}}</p>
<p class="limit">{{T "aboutzombo.limit" "Anything at all. The only limit is yourself."}}</p>
<p class="nod">{{T "aboutzombo.nod" "A nod to zombo.com (1999), with a wave to xkcd 3338, “Internet Friends”."}}</p>
</main></body></html>{{end}}
`))
})
