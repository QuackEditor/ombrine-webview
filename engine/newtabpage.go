package engine

import (
	"bytes"
	"encoding/base64"
	htmltemplate "html/template"
	"image"
	"image/png"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"browser/internal/i18n"
	"browser/profile"
	"browser/profile/widgets"
)

// The new tab page (about:newtab), Chromium's NTP without the network:
// the UI loads it in tabs the user opens (Ctrl+T, the + button, a new
// window) while the address bar keeps the keyboard focus. It shows a
// search box for the profile's search engine and shortcut tiles of the
// most visited sites (profile.History.TopSites) with their favicons
// (profile.Favicons, inlined as data: images), and follows the theme
// (prefers-color-scheme). In a private profile it is always dark and only
// explains what a private window keeps; no history is shown there.
//
// Like the other internal pages it is built from a fixed html/template
// (titles escaped, tile links limited to http(s) URLs without
// credentials), runs without scripts in an opaque origin, and web
// content cannot open or frame it (policy.go: other about: pages). It has
// no actions.

const (
	ntpTiles    = 8
	ntpTitleLen = 80 // bytes of a tile title
)

type ntpTile struct {
	ID, Size string
	Link     htmltemplate.URL
	Title    string
	Icon     htmltemplate.URL // data:image/png;base64,... ("" : letter)
	Letter   string
	Badge    string // widgets: Offline / Online: n servers
}

type ntpField struct{ Name, Value string }

type ntpData struct {
	Private      bool
	SharedBM     bool // a private window of a regular run: bookmarks and passwords are the regular profile's (profile.ShareBookmarks)
	Tiles        []ntpTile
	Widgets      []ntpTile        // the user's widgets and games (docs/widgets.md), opened in this tab
	Action       htmltemplate.URL // search form
	Field        string           // query parameter
	Hidden       []ntpField
	EngineName   string
	HistoryEmpty bool
	PrivateText  htmltemplate.HTML // the private window's explanation
}

// newTabPage builds about:newtab; ok is false for other URLs.
func (p *Page) newTabPage(u *url.URL) (string, bool) {
	if aboutName(u) != "newtab" {
		return "", false
	}
	prof := p.cfg.Profile
	d := ntpData{Private: prof.Private(), SharedBM: prof.BookmarksShared()}
	prefs := profile.DefaultPrefs()
	if prof != nil {
		prefs = prof.Prefs().Get()
	}
	d.Action, d.Field, d.Hidden, d.EngineName = ntpSearchForm(prefs)
	if d.Private {
		kept := i18n.T("newtabpage.private_kept_files", "Files you download are kept.")
		if d.SharedBM {
			kept = i18n.T("newtabpage.private_kept_shared", "Bookmarks you add, passwords you choose to save and files you download are kept.")
		}
		d.PrivateText = markupHTML(i18n.T("newtabpage.private_text", "Others who use this device won't see your activity here. Pages you open in private windows are not kept in the browser's history, and their cookies, site data and cache are deleted when you close {all}.", "all", emph(i18n.T("newtabpage.private_all", "all private windows"))) + " " + kept)
	}
	if prof != nil && !d.Private {
		favs := prof.Favicons()
		for _, s := range prof.History().TopSites(ntpTiles) {
			link := ntpLink(s.URL)
			if link == "" {
				continue
			}
			pu, _ := url.Parse(s.URL)
			host := strings.TrimPrefix(strings.ToLower(pu.Hostname()), "www.")
			t := ntpTile{Link: link, Title: ntpClip(s.Title, ntpTitleLen)}
			if strings.TrimSpace(t.Title) == "" {
				t.Title = host
			}
			if pix := favs.Get(strings.ToLower(pu.Scheme + "://" + pu.Host)); pix != nil {
				t.Icon = ntpIconURL(pix)
			}
			if t.Icon == "" {
				r, _ := utf8.DecodeRuneInString(host)
				t.Letter = strings.ToUpper(string(r))
			}
			d.Tiles = append(d.Tiles, t)
		}
		d.HistoryEmpty = len(d.Tiles) == 0
		d.Widgets = ntpWidgets(prof)
		if p.cfg.RunWidgetTile == nil || p.cfg.PhoneUI {
			for i := range d.Widgets {
				d.Widgets[i].Size = ""
			}
		}
	}
	var buf bytes.Buffer
	if err := ntpTemplate.Execute(&buf, d); err != nil {
		return errorPageHTML("about:newtab", err), true
	}
	return buf.String(), true
}

// ntpWidgets returns tiles for the profile's first widgets and games;
// the badge (Offline or Online) is drawn by the browser in the title.
func ntpWidgets(prof *profile.Profile) []ntpTile {
	s, err := prof.Widgets()
	if err != nil || s == nil {
		return nil
	}
	var out []ntpTile
	list := s.List()
	slices.SortStableFunc(list, func(a, b widgets.Widget) int {
		if (a.Tile == "") == (b.Tile == "") {
			return 0
		}
		if a.Tile != "" {
			return -1
		}
		return 1
	})
	for _, w := range list {
		if len(out) == ntpTiles {
			break
		}
		badge := i18n.T("internalpages_widgets.badge_offline", "Offline")
		if w.Kind == widgets.Online {
			badge = i18n.T("internalpages_widgets.badge_online", "Online: {n, plural, one {# server} other {# servers}}", "n", len(w.Servers))
		}
		r, _ := utf8.DecodeRuneInString(w.Name)
		size := w.Tile
		if size != "" && !slices.Contains(widgetSizes(s, w.ID), size) {
			size = ""
		}
		out = append(out, ntpTile{Icon: ntpIconURL(w.Icon), ID: string(w.ID), Size: size, Link: htmltemplate.URL(w.ID.Origin() + "/"), Title: ntpClip(w.Name, ntpTitleLen),
			Letter: strings.ToUpper(string(r)), Badge: badge})
	}
	return out
}

// ntpSearchForm returns the GET form searching with the profile's engine:
// the template URL's query parameter holding %s becomes the text field
// and its other parameters hidden fields. The built-in engine, or a
// template whose %s is not a whole query value, uses about:search.
func ntpSearchForm(prefs profile.Prefs) (action htmltemplate.URL, field string, hidden []ntpField, name string) {
	const mark = "ntpquerymark"
	action, field, name = "about:search", "q", i18n.T("newtabpage.the_web", "the web")
	for _, e := range profile.SearchEngines {
		if e.ID == prefs.SearchEngine && e.Template != "" {
			name = e.Name
		}
	}
	t := profile.SearchURL(prefs, mark)
	if t == "" {
		return action, field, nil, name
	}
	u, err := url.Parse(t)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.Contains(u.Path, mark) {
		return action, field, nil, name
	}
	q := u.Query()
	f := ""
	for k, vs := range q {
		if len(vs) == 1 && vs[0] == mark {
			f = k
		}
	}
	if f == "" {
		return action, field, nil, name
	}
	for k, vs := range q {
		if k == f {
			continue
		}
		for _, v := range vs {
			if len(hidden) < 16 {
				hidden = append(hidden, ntpField{k, v})
			}
		}
	}
	u.RawQuery, u.Fragment = "", ""
	return htmltemplate.URL(u.String()), f, hidden, name
}

// ntpLink returns s as a tile link if it is an http(s) URL without
// credentials.
func ntpLink(s string) htmltemplate.URL {
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || len(s) > 8<<10 {
		return ""
	}
	return htmltemplate.URL(u.String())
}

// ntpIconURL encodes a stored favicon (profile.FaviconSize² premultiplied
// RGBA pixels) as a PNG data: URL.
func ntpIconURL(pix []byte) htmltemplate.URL {
	n := profile.FaviconSize
	if len(pix) != n*n*4 {
		return ""
	}
	img := &image.RGBA{Pix: pix, Stride: 4 * n, Rect: image.Rect(0, 0, n, n)}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return ""
	}
	return htmltemplate.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()))
}

// ntpClip cuts s to at most n bytes at a rune boundary, adding "…".
func ntpClip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

const ntpCSS = `
:root{color-scheme:light dark}
body{margin:0;font-family:sans-serif;background:#fff;color:#202124;min-height:100vh}
main{max-width:640px;margin:0 auto;padding:22vh 24px 40px;text-align:center}
form.search{display:flex;margin:0 auto 36px;max-width:560px}
form.search input[type=search]{flex:1;font-size:16px;padding:12px 20px;border:1px solid #dfe1e5;border-radius:24px;background:#fff;color:#202124;outline:none}
form.search input[type=search]:focus{border-color:#1a73e8;box-shadow:0 1px 6px rgba(32,33,36,.28)}
.tiles{display:flex;flex-wrap:wrap;justify-content:center;gap:4px;max-width:560px;margin:0 auto}
.tile{display:block;width:112px;min-height:112px;border-radius:8px;text-decoration:none;color:#202124;padding-top:16px;box-sizing:border-box}
.tile:hover{background:#f1f3f4}
.tile .ic{display:flex;align-items:center;justify-content:center;width:48px;height:48px;margin:0 auto 10px;border-radius:50%;background:#f1f3f4}
.tile:hover .ic{background:#e8eaed}
.tile img{width:24px;height:24px}
.tile .lt{font-size:20px;color:#5f6368}
.tile .t{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;font-size:13px;line-height:1.23077;padding:0 8px;overflow:hidden;overflow-wrap:anywhere}
.tile:focus-visible,a:focus-visible,button:focus-visible{outline:2px solid #1a73e8;outline-offset:2px}
.hint{color:#5f6368;font-size:14px}
.widgets{max-width:100%;margin-bottom:20px;gap:12px}
.live{width:280px;max-width:100%;border:1px solid #dadce0;border-radius:10px;overflow:hidden}
.live.wide,.live.large{width:576px}
.live canvas{display:block;width:100%;height:auto;background:#eee}
.live a{display:flex;justify-content:space-between;align-items:center;gap:8px;padding:8px 12px;font-size:14px;color:inherit;text-decoration:none}
.live a:hover{text-decoration:underline}
.live .bd{font-size:12px}
.live canvas:focus{outline:2px solid #1a73e8;outline-offset:-2px}
.tile .bd{display:block;font-size:11px;color:#5f6368;margin-top:2px}
.more{margin-top:28px;font-size:14px}
.more a{color:#1a73e8;text-decoration:none}
.more a:hover{text-decoration:underline}
@media (prefers-color-scheme: dark){
body{background:#202124;color:#e8eaed}
form.search input[type=search]{background:#303134;border-color:#5f6368;color:#e8eaed}
form.search input[type=search]:focus{border-color:#8ab4f8;box-shadow:none}
.tile{color:#e8eaed}
.tile:hover{background:#303134}
.tile .ic,.tile:hover .ic{background:#3c4043}
.tile .lt,.hint,.tile .bd{color:#bdc1c6}
.widgets{border-top-color:#3c4043}
.more a{color:#8ab4f8}
.tile:focus-visible,a:focus-visible,button:focus-visible{outline-color:#8ab4f8}
}
html.private{color-scheme:dark}
html.private body{background:#241f2d;color:#ece8f2}
.private main{max-width:720px;padding-top:12vh;text-align:left}
.private .glyph{width:72px;height:72px;margin:0 0 20px;border-radius:50%;background:#302a3a;display:flex;align-items:center;justify-content:center}
.private h1{font-size:28px;font-weight:normal;margin:0 0 16px}
.private p{line-height:1.6;color:#d4cee0;margin:0 0 20px}
.private .cols{display:flex;gap:40px;flex-wrap:wrap}
.private .cols div{flex:1;min-width:240px}
.private h2{font-size:15px;margin:0 0 6px;color:#ece8f2}
.private ul{margin:0;padding-left:20px;line-height:1.7;color:#d4cee0}
.private b{color:#c9a0ff;font-weight:normal}
html.private a:focus-visible{outline-color:#c9a0ff}
`

// The <title> stays "New Tab": the tab strip shows that placeholder title
// translated (ui/tabstrip.go).
var ntpTemplate = lazyTemplate(func() *htmltemplate.Template {
	return htmltemplate.Must(htmltemplate.New("ntp").Funcs(i18n.Funcs()).Parse(`<!DOCTYPE html>
<html lang="{{Lang}}"{{if .Private}} class="private"{{end}}><head><meta charset="utf-8"><title>New Tab</title><style>` + ntpCSS + `</style></head><body><main>
{{if .Private}}<div class="glyph"><svg width="40" height="40" viewBox="0 0 40 40" aria-hidden="true"><g fill="#c9a0ff"><rect x="12" y="7" width="16" height="9" rx="3"/><rect x="6" y="16" width="28" height="3" rx="1.5"/></g><g fill="none" stroke="#c9a0ff" stroke-width="2.6"><circle cx="13" cy="27" r="5"/><circle cx="27" cy="27" r="5"/><path d="M18 27h4"/></g></svg></div>
<h1>{{T "newtabpage.private_title" "You're in a private window"}}</h1>
<p>{{.PrivateText}}</p>
<div class="cols"><div><h2>{{T "newtabpage.wont_save" "The browser won't save"}}</h2><ul><li>{{T "newtabpage.wont_save_history" "Your browsing history"}}</li><li>{{T "newtabpage.wont_save_cookies" "Cookies and site data"}}</li><li>{{T "newtabpage.wont_save_forms" "Information entered in forms"}}</li></ul></div>
<div><h2>{{T "newtabpage.visible_to" "Your activity might still be visible to"}}</h2><ul><li>{{T "newtabpage.visible_sites" "Websites you visit"}}</li><li>{{T "newtabpage.visible_employer" "Your employer or school"}}</li><li>{{T "newtabpage.visible_isp" "Your internet service provider"}}</li></ul></div></div>
{{else}}<form class="search" action="{{.Action}}" method="get" role="search">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="search" name="{{.Field}}" maxlength="` + "2048" + `" placeholder="{{T "newtabpage.search_ph" "Search {engine}" "engine" .EngineName}}" aria-label="{{T "newtabpage.search_ph" "Search {engine}" "engine" .EngineName}}"></form>
{{if .Widgets}}<nav class="tiles widgets" aria-label="{{T "newtabpage.your_widgets" "Your apps and games"}}">{{range .Widgets}}{{if .Size}}<div class="live {{.Size}}"><canvas tabindex="-1" data-widget="{{.ID}}" aria-label="{{.Title}}" width="{{if eq .Size "small"}}280{{else}}576{{end}}" height="{{if eq .Size "large"}}480{{else}}240{{end}}"></canvas><a href="{{.Link}}"><span>{{.Title}} ↗</span><span class="bd">{{.Badge}}</span></a></div>{{else}}<a class="tile" href="{{.Link}}" title="{{.Title}} ({{.Badge}})"><span class="ic">{{if .Icon}}<img src="{{.Icon}}" alt="">{{else}}<span class="lt">{{.Letter}}</span>{{end}}</span><span class="t">{{.Title}}</span><span class="bd">{{.Badge}}</span></a>{{end}}{{end}}</nav>{{end}}
{{if .Tiles}}<nav class="tiles" aria-label="{{T "newtabpage.shortcuts" "Shortcuts"}}">{{range .Tiles}}<a class="tile" href="{{.Link}}" title="{{.Title}}"><span class="ic">{{if .Icon}}<img src="{{.Icon}}" alt="">{{else}}<span class="lt">{{.Letter}}</span>{{end}}</span><span class="t">{{.Title}}</span></a>{{end}}</nav>
{{else if .HistoryEmpty}}<p class="hint">{{T "newtabpage.hint" "Sites you visit often will appear here."}}</p>{{end}}
<p class="more"><a href="about:apps">{{T "newtabpage.widgets" "App Library"}}</a></p>
{{end}}</main></body></html>`))
})
