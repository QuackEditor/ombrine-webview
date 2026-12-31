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
	"errors"
	htmltemplate "html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"browser/internal/i18n"
	"browser/internal/widgetid"
	"browser/profile/widgets"
)

func init() {
	channelPages["apps"] = (*Page).widgetsPage
}

type wgRow struct {
	Sizes                            []string
	Tile                             string
	ID, Name, Badge, Source, Changed string
	URL                              htmltemplate.URL // app://<id>/, built from a valid ID
	Online, CanUndo                  bool
	Servers                          []string
	Just                             bool // made or changed by the last action
}

type wgVersion struct {
	Rev   int
	When  string
	Bytes int64
}
type wgPage struct {
	History  *wgRow
	Versions []wgVersion
	Current  int
	Msg, Err string
	Rows     []wgRow
	Ask      *wgRow // delete confirmation
}

var widgetsTemplate = lazyTemplate(func() *htmltemplate.Template {
	return htmltemplate.Must(htmltemplate.New("apps").Funcs(i18n.Funcs()).Parse(`<!DOCTYPE html>
<html lang="{{Lang}}"><head><meta charset="utf-8"><title>{{T "internalpages_widgets.title" "Apps and games"}}</title><style>` + internalCSS + `
.wg{display:flex;flex-wrap:wrap;gap:14px;align-items:center;padding:10px 0;border-bottom:1px solid #eee}
.wg.just{background:#f4f9ff}
.wg .bd{flex:1;min-width:0}
.wg .nm{font-size:15px;word-break:break-word}
.wg .dt{color:#555;font-size:13px;margin-top:2px;word-break:break-all}
.badge{display:inline-block;font-size:11px;border-radius:3px;padding:0 5px;margin-left:8px;border:1px solid #7a9;color:#275}
.badge.on{border-color:#d9a040;color:#8a5a00}
.wg form{margin:0;display:inline}
.wg .acts{display:flex;gap:10px;align-items:center;flex-wrap:wrap}
.wg input[type=text]{width:12em}
.ask{border:1px solid #e0b060;background:#fff8ec;padding:12px 14px;border-radius:6px;margin:12px 0}
.ask form{margin:12px 0}
@media (prefers-color-scheme: dark){
.wg.just{background:#263449}
.ask{background:#332c21}
.wg .dt{color:#bdc1c6}
.badge{color:#8edbb4}
.badge.on{color:#ffd27a}
}
</style></head><body>
<header><h1>{{T "internalpages_widgets.title" "Apps and games"}}</h1><nav><a href="about:settings">{{T "common.settings" "Settings"}}</a><a href="about:history">{{T "internalpages.nav_history" "History"}}</a></nav></header>
<main>
<p class="note">{{T "internalpages_widgets.intro" "Apps and games run in the browser, each in its own space. An offline one never uses the network. An online one reaches only the servers you approved. None of them can see your websites, cookies, passwords or each other."}}</p>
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
<strong>{{T "internalpages_widgets.version" "Version {n}" "n" .Rev}}</strong> · {{.When}} · {{T "internalpages_widgets.bytes" "{n} bytes" "n" .Bytes}}
{{if eq .Rev $.Current}}<span class="badge">{{T "internalpages_widgets.current" "Current"}}</span>{{else}}
<button type="submit" name="do" value="restore" data-guard>{{T "internalpages_widgets.restore" "Restore"}}</button>{{end}}
</form>
{{end}}
<a href="about:apps">{{T "common.cancel" "Cancel"}}</a>
</section>
{{end}}
<h2>{{T "internalpages_widgets.yours" "Your apps and games"}}</h2>
{{if not .Rows}}<p class="note">{{T "internalpages_widgets.none" "You have no apps or games yet."}}</p>{{end}}
{{range $row := .Rows}}<div class="wg{{if .Just}} just{{end}}"><div class="bd">
<div class="nm"><a href="{{.URL}}">{{.Name}}</a><span class="badge{{if .Online}} on{{end}}">{{.Badge}}</span></div>
<div class="dt">{{.Source}} · {{T "internalpages_widgets.changed" "changed {date}" "date" .Changed}}{{if .Online}} · {{range $i, $s := .Servers}}{{if $i}}, {{end}}{{$s}}{{end}}{{end}}</div></div>
<div class="acts">
<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><input type="text" name="name" value="{{.Name}}" maxlength="64" aria-label="{{T "internalpages_widgets.name" "Name"}}"> <button type="submit" class="link" name="do" value="rename">{{T "internalpages_widgets.rename" "Rename"}}</button></form>
{{if .Sizes}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><select name="size" aria-label="{{T "internalpages_widgets.tile" "New tab tile"}}"><option value="">{{T "internalpages_widgets.shortcut" "Shortcut"}}</option>{{range .Sizes}}<option value="{{.}}"{{if eq . $row.Tile}} selected{{end}}>{{if eq . "small"}}280 × 240{{else if eq . "wide"}}576 × 240{{else}}576 × 480{{end}}</option>{{end}}</select> <button type="submit" class="link" name="do" value="tile">{{T "settings.site_styles.apply" "Apply"}}</button></form>{{end}}
{{if .CanUndo}}<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="link" name="do" value="versions">{{T "internalpages_widgets.versions" "Version history"}}</button> <button type="submit" class="link" name="do" value="undo">{{T "internalpages_widgets.undo" "Undo last change"}}</button></form>{{end}}
<form action="about:apps" method="post"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="link danger" name="do" value="delete-ask">{{T "internalpages_widgets.delete_ellipsis" "Delete…"}}</button></form>
</div></div>
{{end}}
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
	var just widgetid.ID
	if ic.Action {
		just = p.widgetsAction(s, q, &d)
	}
	list := s.List()
	for _, w := range list {
		r := wgRow{ID: string(w.ID), Name: w.Name, URL: htmltemplate.URL(w.ID.Origin() + "/"), Online: w.Kind == widgets.Online,
			Servers: w.Servers, Changed: i18n.Format(i18n.DateTime(w.Changed.Local())), Just: w.ID == just}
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
			d.Versions = append(d.Versions, wgVersion{Rev: v.Rev, When: i18n.Format(i18n.DateTime(v.Time.Local())), Bytes: v.Bytes})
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
