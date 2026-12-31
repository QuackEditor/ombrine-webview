package engine

// about:apps: the user's widgets and games (docs/widgets.md). Lists
// them with a badge drawn by the browser (Offline, or Online and the
// number of approved servers), opens them in a tab, and renames,
// undoes the last change of, or deletes them. An internal page of the action channel
// (internalchannel.go): a fixed html/template, no script, opaque origin;
// every change needs a trusted press past the input delay. Deleting asks
// first, saying what is lost.

import (
	"bytes"
	"cmp"
	"errors"
	htmltemplate "html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"browser/internal/i18n"
	"browser/internal/widgetid"
	"browser/profile/widgets"
)

func init() {
	channelPages["apps"] = (*Page).widgetsPage
}

type wgRow struct {
	Release                          int
	Icon, Thumbnail                  htmltemplate.URL
	Favorite, Local                  bool
	Letter                           string
	Tint                             int
	Sizes                            []string
	Tile                             string
	ID, Name, Badge, Source, Changed string
	URL                              htmltemplate.URL // app://<id>/, built from a valid ID
	Online, CanUndo                  bool
	Servers                          []string
	Just                             bool // made or changed by the last action
}

type wgVersion struct {
	Release int
	Rev     int
	When    string
	Bytes   int64
}
type wgPage struct {
	Catalog, Configured, Busy, Ready bool
	Cards                            []catalogCard
	CanPick                          bool
	Review                           *packageReview
	Query, View                      string
	HasApps, CanCreate, Writable     bool
	History                          *wgRow
	Versions                         []wgVersion
	Current                          int
	Msg, Err                         string
	Rows                             []wgRow
	Ask                              *wgRow // delete confirmation
}

var widgetsTemplate = lazyTemplate(func() *htmltemplate.Template {
	return htmltemplate.Must(htmltemplate.New("apps").Funcs(i18n.Funcs()).Parse(`<!DOCTYPE html>
<html lang="{{Lang}}"><head><meta charset="utf-8">` + internalViewportMeta + `<title>{{T "internalpages_widgets.title" "App Library"}}</title><style>` + internalCSS + `

body{background:#f5f7fb;color:#192745}
main{max-width:1080px;margin:0 auto;padding:28px 24px}
.hero,.filters,.cardtop,.actions,.search{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
.hero,.filters,.cardtop{justify-content:space-between}
h1{font-size:30px;letter-spacing:-1px;margin:0}
.filters{margin:24px 0 20px}
.filters nav{display:flex;gap:4px;flex-wrap:wrap}
.filters a,.create,.search button{padding:9px 14px;border-radius:10px;font-size:14px;text-decoration:none}
.filters a{color:inherit}
.filters a[aria-current]{background:#e2e8ff;color:#3443b2;font-weight:bold}
button.create,.search button{background:#384ac6;border:1px solid #384ac6;color:white;font-weight:bold}
.search input{padding:9px 10px;border:1px solid #bac5d8;border-radius:10px;width:180px}
.gallery{display:flex;flex-wrap:wrap;gap:16px;align-items:flex-start}
.wg,.empty{box-sizing:border-box;background:white;border:1px solid #dfe4ef;border-radius:18px;padding:18px}
.wg{width:calc(33.333% - 11px);min-width:0}
.wg.just{border-color:#6473ee}
.empty{padding:38px 20px;text-align:center}
.wg .launch{display:block;color:inherit;text-decoration:none;word-break:break-word}
.wg .nm{font-size:19px;font-weight:bold;margin:16px 0 8px}
.wg .launch:hover .nm{text-decoration:underline}
.icon{display:block;border-radius:14px;background:#4254cc;color:white;width:54px;height:54px;line-height:54px;text-align:center;font-size:26px;font-weight:bold}
.c1{background:#13736e}.c2{background:#ac4734}.c3{background:#8145a7}.c4{background:#24648f}.c5{background:#a33465}
.wg .dt{color:#586581;font-size:13px;word-break:break-word;margin-top:8px}
.actions a,.actions button.link{color:#3348bd;font-size:14px;text-decoration:none;font-weight:bold}
.actions a:hover,.actions button.link:hover{text-decoration:underline}
.note{font-size:13px;line-height:1.55;margin-top:24px}
.wg .actions{margin-top:14px;justify-content:space-between;gap:8px}
.wg form,.hero form,.filters form{margin:0}
.wg summary{cursor:pointer;font-size:14px;font-weight:bold}
.wg details{margin-top:14px;border-top:1px solid #dfe4ef;padding-top:12px}
.wg .acts form{margin-top:10px}
.wg .acts input{max-width:100%;width:9em}
.wg .acts input.path{width:95%;margin:5px 0}
.wg .cover{display:block;width:100%;height:auto;border-radius:10px;margin-bottom:12px}
.wg .acts label,.wg .acts p,.import p{font-size:13px;line-height:1.45}
.import{margin:12px 0 18px;font-size:14px}
.import summary{cursor:pointer;font-weight:bold}
.import input{width:55%;padding:7px}
.import form{margin-top:10px}
.import button,.ask button{padding:7px 12px}
button.star{font-size:21px;background:transparent;color:#63708c;border:0;padding:4px 8px}
button.star.active{color:#ba7000}
@media(max-width:940px){.wg{width:calc(50% - 8px)}}
@media(max-width:620px){main{padding:18px 14px}.wg{width:100%}.search{gap:6px}.search input{width:155px}}
.badge{display:inline-block;font-size:11px;border-radius:3px;padding:0 5px;margin-left:8px;border:1px solid #7a9;color:#275}
.badge.on{border-color:#d9a040;color:#8a5a00}
.ask{border:1px solid #e0b060;background:#fff8ec;padding:12px 14px;border-radius:6px;margin:12px 0}
.ask form{margin:12px 0}
@media (prefers-color-scheme: dark){
body{background:#121620;color:#f0f3ff}.wg,.empty{background:#202635;border-color:#37415b}.actions a,.actions button.link{color:#aab5ff}.wg.just{border-color:#aab5ff}.filters a[aria-current]{color:#e1e6ff;background:#394375}button.star{color:#abb5ca}button.star.active{color:#ffcb6e}
.ask{background:#332c21}
.wg .dt{color:#bdc1c6}
.badge{color:#8edbb4}
.badge.on{color:#ffd27a}
}
</style></head><body>
<main>
<div class="hero"><h1>{{T "internalpages_widgets.title" "App Library"}}</h1>
{{if .CanCreate}}<form action="about:apps" method="post"><button type="submit" class="create" name="do" value="create">+ {{T "library.create" "Create an app"}}</button></form>{{end}}</div>
<div class="filters"><nav>
{{if .Writable}}
<a href="about:apps"{{if not .Catalog}} aria-current="page"{{end}}>{{T "library.mine" "My apps"}}</a>
<a href="about:apps?view=discover"{{if eq .View "discover"}} aria-current="page"{{end}}>{{T "library.discover" "Discover"}}</a>
<a href="about:apps?view=updates"{{if eq .View "updates"}} aria-current="page"{{end}}>{{T "library.updates" "Updates"}}</a>
</nav></div><div class="filters"><nav>
{{end}}
{{if .Catalog}}
{{if .Busy}}<span role="status">{{T "library.fetching" "Loading and verifying…"}}</span>{{else if .Configured}}
<form action="about:apps" method="post"><button type="submit" class="create" name="do" value="catalog-refresh">{{T "library.refresh" "Refresh catalogue"}}</button></form>
{{end}}
{{else}}
<a href="about:apps"{{if eq .View ""}} aria-current="page"{{end}}>{{T "library.all" "All apps"}}</a>
<a href="about:apps?view=favorites"{{if eq .View "favorites"}} aria-current="page"{{end}}>{{T "library.favorites" "Favorites"}}</a>
<a href="about:apps?view=recent"{{if eq .View "recent"}} aria-current="page"{{end}}>{{T "library.recent" "Recent"}}</a>
{{end}}</nav>
<form class="search" method="get" action="about:apps"><input type="hidden" name="view" value="{{.View}}"><input type="text" name="q" value="{{.Query}}" maxlength="128" aria-label="{{T "library.search" "Search apps"}}" placeholder="{{T "library.search" "Search apps"}}"><button type="submit">{{T "common.search" "Search"}}</button></form></div>
{{if .Writable}}
{{if .Review}}{{with .Review}}
<section class="ask" role="alertdialog"><h2>{{T "library.review" "Review app"}}</h2>
<p><strong>{{.Name}}</strong>{{if .Publisher}} · {{.Publisher}}{{end}} · {{T "internalpages_widgets.badge_offline" "Offline"}} · {{T "internalpages_widgets.bytes" "{n} bytes" "n" .Size}}{{if .Release}} · {{T "library.release" "Release {n}" "n" .Release}}{{end}}</p>
{{if .Updates}}
<p>{{T "library.update_trust" "The signing key matches. Update only if you trust the sender. The new code can read and change this copy’s saved data."}}</p>
{{range .Updates}}
<form action="about:apps" method="post">
<input type="hidden" name="path" value="{{$.Review.Path}}"><input type="hidden" name="digest" value="{{$.Review.Digest}}">
<input type="hidden" name="id" value="{{.ID}}"><input type="hidden" name="current" value="{{.Revision}}">
<strong>{{.Name}}</strong> · #{{printf "%.8s" .ID}} · {{T "library.release" "Release {n}" "n" .Release}} → {{$.Review.Release}}
<button type="submit" name="do" value="update-package" data-guard>{{T "library.update" "Update app"}}</button></form>
{{end}}
<p>{{T "library.copy_hint" "A separate copy starts with empty storage."}}</p>
{{else}}<p>{{T "library.trust" "This app is unverified. Install it only if you trust the sender. It will have its own empty storage."}}</p>{{end}}
<form action="about:apps" method="post"><input type="hidden" name="path" value="{{.Path}}"><input type="hidden" name="digest" value="{{.Digest}}">
<a href="{{if $.Catalog}}about:apps?view={{$.View}}{{else}}about:apps{{end}}" data-cancel autofocus>{{T "common.cancel" "Cancel"}}</a> <button type="submit" name="do" value="install" data-guard>{{if .Updates}}{{T "library.install_copy" "Install separate copy"}}{{else}}{{T "library.install" "Install app"}}{{end}}</button></form></section>
{{end}}{{else if not .Catalog}}
{{if .CanPick}}<form class="import" action="about:apps" method="post"><button type="submit" name="do" value="pick-package">{{T "library.import" "Import an app"}}</button></form>
{{else}}<details class="import"><summary>{{T "library.import" "Import an app"}}</summary>
<form action="about:apps" method="post"><label>{{T "library.path" "Full path to a .ombrine file"}}<br><input type="text" name="path" maxlength="4096" required></label>
<button type="submit" name="do" value="review">{{T "library.review" "Review app"}}</button></form></details>
{{end}}{{end}}{{end}}
{{with .Ask}}<div class="ask" role="alertdialog" aria-labelledby="askt"><p id="askt">{{T "internalpages_widgets.delete_ask" "Delete {name}? Its files and its data (saved games, settings) are deleted. This cannot be undone." "name" .Name}}</p>
<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="danger" name="do" value="delete" data-guard>{{T "internalpages_widgets.delete" "Delete"}}</button> <a href="about:apps" data-cancel autofocus>{{T "common.cancel" "Cancel"}}</a></form></div>{{end}}
{{with .History}}
<section class="ask">
<h2>{{T "internalpages_widgets.versions_name" "Version history for {name}" "name" .Name}}</h2>
<p>{{T "internalpages_widgets.restore_info" "Restoring creates a new version. Your saved data stays in place."}}</p>
{{range $.Versions}}
<form action="about:apps" method="post">
<input type="hidden" name="id" value="{{$.History.ID}}">
<input type="hidden" name="current" value="{{$.Current}}">
<input type="hidden" name="version" value="{{.Rev}}">
<strong>{{T "internalpages_widgets.version" "Version {n}" "n" .Rev}}</strong>{{if .Release}} · {{T "library.release" "Release {n}" "n" .Release}}{{end}} · {{.When}} · {{T "internalpages_widgets.bytes" "{n} bytes" "n" .Bytes}}
{{if eq .Rev $.Current}}<span class="badge">{{T "internalpages_widgets.current" "Current"}}</span>{{else}}
<button type="submit" name="do" value="restore" data-guard>{{T "internalpages_widgets.restore" "Restore"}}</button>{{end}}
</form>
{{end}}
<a href="about:apps">{{T "common.cancel" "Cancel"}}</a>
</section>
{{end}}
{{if .Catalog}}
{{if not .Configured}}<div class="empty">{{T "library.no_catalog" "No catalogue is configured. You can still import a package in My apps."}}</div>
{{else if and (not .Busy) (not .Ready)}}<div class="empty">{{T "library.fetch_hint" "Refresh to browse the signed catalogue. Your list of installed apps stays on this device."}}</div>
{{else if and .Ready (not .Cards)}}<div class="empty">{{if .Query}}{{T "library.empty" "No apps match this view."}}{{else if eq .View "updates"}}{{T "library.up_to_date" "No updates are available in this catalogue."}}{{else}}{{T "library.none_published" "No apps have been published yet."}}{{end}}</div>{{end}}
<div class="gallery">
{{range .Cards}}<article class="wg">
<div class="cardtop"><span class="icon c{{.Tint}}">{{.Letter}}</span><span class="badge">{{if .Update}}{{T "library.new_release" "Update available"}}{{else if .Installed}}{{T "library.present" "Installed"}}{{else}}{{T "internalpages_widgets.badge_offline" "Offline"}}{{end}}</span></div>
<div class="nm">{{.Name}}</div><div class="dt">{{.Publisher}} · {{T "library.release" "Release {n}" "n" .Release}}</div>
<p>{{.Description}}</p><div class="dt">{{T "internalpages_widgets.bytes" "{n} bytes" "n" .Size}}</div>
{{if not $.Busy}}<form class="actions" action="about:apps" method="post"><input type="hidden" name="digest" value="{{.Digest}}"><button type="submit" class="link" name="do" value="catalog-review">{{if .Update}}{{T "library.review_update" "Review update"}}{{else}}{{T "library.review" "Review app"}}{{end}}</button></form>{{end}}</article>{{end}}
</div>
{{else}}
{{if not .Rows}}<div class="empty">{{if .HasApps}}{{T "library.empty" "No apps match this view."}} <a href="about:apps">{{T "library.all" "All apps"}}</a>{{else}}<h2>{{T "internalpages_widgets.none" "You have no apps or games yet."}}</h2>{{if .CanCreate}}<p>{{T "library.start" "Describe an app in the AI tab, try the preview, then save it here."}}</p>{{end}}{{end}}</div>{{end}}
<div class="gallery">
{{range $row := .Rows}}<article class="wg{{if .Just}} just{{end}}">
{{if .Thumbnail}}<a href="{{.URL}}" aria-label="{{.Name}}"><img class="cover" src="{{.Thumbnail}}" alt=""></a>{{end}}
<div class="cardtop"><a class="launch" href="{{.URL}}" aria-label="{{.Name}}">{{if .Icon}}<img class="icon" src="{{.Icon}}" alt="">{{else}}<span class="icon c{{.Tint}}">{{.Letter}}</span>{{end}}</a>
{{if $.Writable}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}">
{{if .Favorite}}<button class="star active" type="submit" name="do" value="unfavorite" aria-label="{{T "library.remove" "Remove from favorites"}}">★</button>{{else}}<button class="star" type="submit" name="do" value="favorite" aria-label="{{T "library.add" "Add to favorites"}}">☆</button>{{end}}</form>{{end}}</div>
<a class="launch" href="{{.URL}}"><div class="nm">{{.Name}}</div></a>
<div class="dt">{{.Source}}{{if .Release}} · {{T "library.release" "Release {n}" "n" .Release}}{{end}}{{if .Release}} · #{{printf "%.8s" .ID}}{{end}}<span class="badge{{if .Online}} on{{end}}">{{.Badge}}</span>{{if .Online}} · {{range $i, $s := .Servers}}{{if $i}}, {{end}}{{$s}}{{end}}{{end}}</div>
<div class="actions"><a href="{{.URL}}">{{T "library.open" "Open"}}</a>
{{if and $.CanCreate .Local}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="link" name="do" value="edit">{{T "assistant_preview.edit" "Edit app with AI"}}</button></form>{{end}}</div>
{{if $.Writable}}<details><summary>{{T "library.manage" "Manage"}}</summary><div class="dt">{{T "internalpages_widgets.changed" "changed {date}" "date" .Changed}}</div>
<div class="acts">
<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}">
{{if $.CanPick}}<button type="submit" name="do" value="pick-icon" class="link">{{T "library.pick_icon" "Choose an app icon"}}</button>{{else}}
<label>{{T "library.icon_path" "Icon image path (PNG or JPEG)"}}<br><input class="path" type="text" name="path" maxlength="4096"></label>
<button type="submit" name="do" value="icon" class="link">{{T "library.icon" "Set icon"}}</button>{{end}}
{{if .Icon}} <button type="submit" name="do" value="reset-icon" class="link">{{T "library.reset" "Reset icon"}}</button>{{end}}</form>
{{if .Local}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><p>{{T "library.sharing" "Packages include source files and the custom icon. Check your code for private information before sharing."}}</p>
<button type="submit" class="link" name="do" value="package" data-guard>{{T "library.package" "Export app package"}}</button></form>{{end}}
{{if .Local}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="link" name="do" value="duplicate">{{T "library.duplicate" "Duplicate"}}</button> <button type="submit" class="link" name="do" value="export" data-guard>{{T "library.export" "Export source"}}</button></form>{{end}}
<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><input type="text" name="name" value="{{.Name}}" maxlength="64" aria-label="{{T "internalpages_widgets.name" "Name"}}"> <button type="submit" class="link" name="do" value="rename">{{T "internalpages_widgets.rename" "Rename"}}</button></form>
{{if .Sizes}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><select name="size" aria-label="{{T "internalpages_widgets.tile" "New tab tile"}}"><option value="">{{T "internalpages_widgets.shortcut" "Shortcut"}}</option>{{range .Sizes}}<option value="{{.}}"{{if eq . $row.Tile}} selected{{end}}>{{if eq . "small"}}280 × 240{{else if eq . "wide"}}576 × 240{{else}}576 × 480{{end}}</option>{{end}}</select> <button type="submit" class="link" name="do" value="tile">{{T "settings.site_styles.apply" "Apply"}}</button></form>{{end}}
{{if .CanUndo}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="link" name="do" value="versions">{{T "internalpages_widgets.versions" "Version history"}}</button> <button type="submit" class="link" name="do" value="undo">{{T "internalpages_widgets.undo" "Undo last change"}}</button></form>{{end}}
<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="link danger" name="do" value="delete-ask">{{T "internalpages_widgets.delete_ellipsis" "Delete…"}}</button></form>
</div></details>{{end}}</article>
{{end}}
</div>
{{end}}
<p class="note">{{T "internalpages_widgets.intro" "Apps and games run in the browser, each in its own space. An offline one never uses the network. An online one reaches only the servers you approved. None of them can see your websites, cookies, passwords or each other."}}</p>
</main>
{{if .Err}}<div id="toast" class="toast" role="status">{{.Err}}</div>{{else if .Msg}}<div id="toast" class="toast" role="status">{{.Msg}}</div>{{end}}
</body></html>`))
})

func (p *Page) widgetsPage(q url.Values, ic *ipCtx) string {
	var d wgPage
	prof := p.cfg.Profile
	if prof == nil {
		d.Err = i18n.T("internalpages_widgets.unavailable", "Apps and games are not available here.")
		return renderWidgets(d)
	}
	s, err := prof.Widgets()
	if err != nil || s == nil {
		d.Err = i18n.T("internalpages_widgets.unavailable", "Apps and games are not available here.")
		return renderWidgets(d)
	}
	d.Query = strings.TrimSpace(clipUTF8(q.Get("q"), 512))
	d.View = q.Get("view")
	if !prof.Private() && (d.View == "discover" || d.View == "updates") {
		d.Catalog = true
		d.Writable = true
		p.catalogPage(s, &d, q, ic.Action)
		return renderWidgets(d)
	}
	if d.View != "recent" && d.View != "favorites" {
		d.View = ""
	}
	d.Writable = !prof.Private()
	d.CanPick = d.Writable && p.cfg.PickAppFile != nil
	if d.Writable && !ic.Action && p.cfg.TakeAppPackage != nil {
		if path := p.cfg.TakeAppPackage(); path != "" {
			reviewAppPackage(s, &d, path, nil)
		}
	}
	d.CanCreate = d.Writable && p.cfg.OpenAppEditor != nil
	var just widgetid.ID
	if ic.Action && d.Writable {
		just = p.widgetsAction(s, q, &d)
	}
	list := s.List()
	d.HasApps = len(list) > 0
	slices.SortStableFunc(list, func(a, b widgets.Widget) int {
		if d.View == "recent" {
			return cmp.Compare(b.LastOpened, a.LastOpened)
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	for _, w := range list {
		if (d.View == "favorites" && !w.Favorite) || (d.View == "recent" && w.LastOpened == 0) || !strings.Contains(strings.ToLower(w.Name), strings.ToLower(d.Query)) {
			continue
		}
		letter, _ := utf8.DecodeRuneInString(w.Name)
		r := wgRow{
			Favorite: w.Favorite, Local: w.Kind == widgets.Offline && w.Source == widgets.Made,
			Letter: strings.ToUpper(string(letter)), Tint: int(w.ID[0]) % 6,
			ID: string(w.ID), Name: w.Name, URL: htmltemplate.URL(w.ID.Origin() + "/"), Online: w.Kind == widgets.Online,
			Servers: w.Servers, Changed: i18n.Format(i18n.DateTime(w.Changed.Local())), Just: w.ID == just}
		r.Icon = ntpIconURL(w.Icon)
		if d.Writable {
			r.Thumbnail = libraryThumbnail(s.Thumbnail(w.ID))
		}
		if p.cfg.RunWidgetTile != nil {
			r.Tile = w.Tile
			r.Sizes = widgetSizes(s, w.ID)
		}
		r.CanUndo = s.CanUndo(w.ID)
		if r.Online {
			r.Badge = i18n.T("internalpages_widgets.badge_online", "Online: {n, plural, one {# server} other {# servers}}", "n", len(w.Servers))
		} else {
			r.Badge = i18n.T("internalpages_widgets.badge_offline", "Offline")
		}
		switch w.Source {
		case widgets.Imported:
			if installed, ok := s.InstalledRelease(w.ID); ok {
				r.Release = installed.Release
			}
			r.Source = i18n.T("internalpages_widgets.src_imported", "Imported")
		case widgets.Library:
			r.Source = i18n.T("internalpages_widgets.src_library", "From the Library")
		default:
			r.Source = i18n.T("internalpages_widgets.src_made", "Made here")
		}
		if d.Ask != nil && d.Ask.ID == r.ID {
			d.Ask.Name = r.Name
		}
		d.Rows = append(d.Rows, r)
	}
	return renderWidgets(d)
}

// widgetsAction carries out a verified action and returns the widget to
// highlight.
func (p *Page) widgetsAction(s *widgets.Store, q url.Values, d *wgPage) widgetid.ID {
	do := q.Get("do")
	if do == "pick-package" && d.CanPick {
		p.chooseLibraryFile("")
		return ""
	}
	if do == "review" || do == "install" || do == "update-package" {
		return reviewAppPackage(s, d, q.Get("path"), q)
	}
	if do == "create" && d.CanCreate {
		p.cfg.OpenAppEditor("")
		return ""
	}
	id, ok := widgetid.Parse(q.Get("id"))
	if !ok {
		d.Err = i18n.T("internalpages_widgets.gone", "That app no longer exists.")
		return ""
	}
	w, ok := s.Get(id)
	if !ok {
		d.Err = i18n.T("internalpages_widgets.gone", "That app no longer exists.")
		return ""
	}
	switch do {
	case "pick-icon":
		if d.CanPick {
			p.chooseLibraryFile(id)
		}
		return ""
	case "icon", "reset-icon":
		var pix []byte
		var err error
		if do == "icon" {
			pix, err = readAppIcon(q.Get("path"))
		}
		if err != nil {
			d.Err = i18n.T("library.icon_error", "Choose a PNG or JPEG up to 4 MiB and 2048 pixels per side.")
			return ""
		}
		if err = s.SetIcon(id, pix); err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		return id
	case "package":
		file, err := exportPackage(p.cfg.Profile, s, id)
		if err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		d.Msg = i18n.T("library.packaged", "App package saved to {path}.", "path", file)
		return id
	case "edit":
		if d.CanCreate && w.Kind == widgets.Offline && w.Source == widgets.Made {
			p.cfg.OpenAppEditor(id)
		}
		return ""
	case "favorite", "unfavorite":
		if err := s.SetFavorite(id, do == "favorite"); err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		return id
	case "duplicate":
		copy, err := s.Duplicate(id, i18n.T("library.copy", "Copy of {name}", "name", w.Name))
		if err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		d.Msg = i18n.T("library.copied", "Created {name} with separate storage.", "name", copy.Name)
		return copy.ID
	case "export":
		file, err := exportAppSource(p.cfg.Profile, s, id)
		if err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		d.Msg = i18n.T("library.exported", "Source saved to {path}.", "path", file)
		return id
	case "tile":
		size := q.Get("size")
		if p.cfg.RunWidgetTile == nil || size != "" && !slices.Contains(widgetSizes(s, id), size) {
			d.Err = widgetErr(widgets.ErrLimit)
			return ""
		}
		if err := s.SetTile(id, size); err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		return id
	case "rename":
		name := widgets.CleanName(q.Get("name"))
		if err := s.Rename(id, name); err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		d.Msg = i18n.T("internalpages_widgets.renamed", "Renamed to {name}.", "name", name)
		return id
	case "versions":
		history, err := s.History(id)
		if err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		if len(history) < 2 {
			d.Err = widgetErr(widgets.ErrNothingUndo)
			return ""
		}
		d.History = &wgRow{ID: string(id), Name: w.Name}
		d.Current = history[0].Rev
		for _, v := range history {
			d.Versions = append(d.Versions, wgVersion{Release: v.Release, Rev: v.Rev, When: i18n.Format(i18n.DateTime(v.Time.Local())), Bytes: v.Bytes})
		}
		return id
	case "restore":
		cur, _ := strconv.Atoi(q.Get("current"))
		target, _ := strconv.Atoi(q.Get("version"))
		if _, err := s.Restore(id, cur, target); err != nil {
			d.Err = i18n.T("internalpages_widgets.restore_failed", "Could not restore this version. Reopen version history and try again.")
			return ""
		}
		d.Msg = i18n.T("internalpages_widgets.restored", "Restored version {n} of {name}.", "n", target, "name", w.Name)
		return id
	case "undo":
		if _, err := s.Undo(id); err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		d.Msg = i18n.T("internalpages_widgets.undone", "The last change to {name} was undone.", "name", w.Name)
		return id
	case "delete-ask":
		d.Ask = &wgRow{ID: string(id), Name: w.Name}
		return ""
	case "delete":
		if err := p.cfg.Profile.DeleteWidget(id); err != nil {
			d.Err = widgetErr(err)
			return ""
		}
		d.Msg = i18n.T("internalpages_widgets.deleted", "{name} was deleted.", "name", w.Name)
	}
	return ""
}

// A manifest may offer only the browser's three fixed tile sizes.
func widgetSizes(s *widgets.Store, id widgetid.ID) []string {
	m := s.Manifest(id)
	var out []string
	for _, size := range []string{"small", "wide", "large"} {
		if slices.Contains(m.Sizes, size) {
			out = append(out, size)
		}
	}
	return out
}

// widgetErr is a store error in the UI language.
func widgetErr(err error) string {
	switch {
	case errors.Is(err, widgets.ErrPackageMismatch):
		return i18n.T("library.stale", "This update no longer matches the installed app. Review the package again.")
	case errors.Is(err, widgets.ErrNothingUndo):
		return i18n.T("internalpages_widgets.nothing_undo", "There is no earlier version to go back to.")
	case errors.Is(err, widgets.ErrBadName):
		return i18n.T("internalpages_widgets.bad_name", "Enter a name.")
	case errors.Is(err, widgets.ErrLimit):
		return i18n.T("internalpages_widgets.limit", "This would go past the limits for apps and games.")
	}
	return i18n.T("internalpages_widgets.failed", "That did not work: {err}", "err", clipUTF8(strings.TrimPrefix(err.Error(), "widgets: "), 200))
}

func renderWidgets(d wgPage) string {
	var buf bytes.Buffer
	if err := widgetsTemplate.Execute(&buf, d); err != nil {
		return errorPageHTML("about:apps", err)
	}
	return buf.String()
}
