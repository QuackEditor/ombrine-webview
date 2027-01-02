package engine

import (
	"context"
	"encoding/base64"
	htmltemplate "html/template"
	"net/url"
	"slices"
	"strings"
	"time"

	"browser/internal/appcatalog"
	"browser/internal/i18n"
	"browser/profile/widgets"
)

func sameCatalogEntry(a, b appcatalog.Entry) bool {
	return a.Slug == b.Slug && a.Name == b.Name && a.Digest == b.Digest && a.Release == b.Release && a.Kind == b.Kind && slices.Equal(a.Servers, b.Servers)
}

type catalogCard struct {
	appcatalog.Entry
	Letter            string
	Tint              int
	Installed, Update bool
	URL, Image        htmltemplate.URL
}
type catalogRequest struct {
	entry                appcatalog.Entry
	pkg                  *widgets.Package
	busy, failed, launch bool
}

func (p *Page) catalogPage(s *widgets.Store, d *wgPage, q url.Values, action bool) {
	source := p.cfg.AppCatalog
	if source == nil || !d.Writable {
		return
	}
	d.Configured = true
	d.Bundled = source.Bundled()
	if action && p.cur != nil && p.cur.channelOK() && p.cur.ipage.name == "apps" {
		ds := p.cur
		req := ds.ipage.catalog
		do := q.Get("do")
		switch do {
		case "catalog-refresh", "catalog-review", "catalog-launch":
			if do == "catalog-launch" && (!source.Bundled() || d.View != "discover") {
				return
			}
			if req == nil || !req.busy {
				req = &catalogRequest{busy: true, launch: do == "catalog-launch"}
				if do != "catalog-refresh" {
					entry, ok := source.Lookup(q.Get("digest"))
					if !ok {
						d.Err = catalogError()
						return
					}
					req.entry = entry
					// Online apps always need their server list reviewed.
					if entry.Kind == string(widgets.Online) {
						req.launch = false
					}
				}
				ds.ipage.catalog = req
				p.loadCatalog(ds, source, req)
			}
			d.Busy = true
		case "catalog-ready":
			if req == nil || req.failed || req.busy {
				d.Err = catalogError()
				break
			}
			if req.pkg != nil {
				a := req.entry
				if current, ok := source.Lookup(a.Digest); !ok || !sameCatalogEntry(current, a) {
					d.Err = catalogError()
					break
				}
				if req.launch {
					ds.ipage.catalog = nil
					raw, _ := base64.StdEncoding.DecodeString(a.Icon)
					icon, _ := decodeAppIcon(raw)
					id, err := s.OpenBundled(req.pkg, icon)
					if err != nil {
						d.Err = widgetErr(err)
						break
					}
					p.post("navigation", func() {
						if p.cur == ds && ds.channelOK() {
							p.navigate(navRequest{url: id.Origin() + "/", userTyped: true})
						}
					})
					break
				}
				d.Review = reviewOf(req.pkg, "", a.Digest, s.PackageUpdates(req.pkg))
				d.Review.Publisher = a.Publisher
			}
		case "install", "update-package":
			if req == nil || req.pkg == nil || req.busy {
				d.Err = catalogError()
				break
			}
			ds.ipage.catalog = nil
			if current, ok := source.Lookup(req.entry.Digest); !ok || !sameCatalogEntry(current, req.entry) {
				d.Err = catalogError()
				break
			}
			applyReviewedPackage(s, d, req.pkg, req.entry.Digest, q)
		}
	}
	c := source.Current()
	if c == nil {
		return
	}
	d.Ready = true
	installed := s.InstalledCopies()
	for i, a := range c.Apps {
		kind := widgets.Kind(a.Kind)
		if kind == "" {
			kind = widgets.Offline
		}
		var versions []widgets.InstalledRelease
		for _, version := range installed[a.SigningID] {
			if w, ok := s.Get(version.ID); ok && w.MatchesPermissions(kind, a.Servers) {
				versions = append(versions, version)
			}
		}
		card := catalogCard{Entry: a, Installed: len(versions) > 0, Letter: strings.ToUpper(string([]rune(a.Name)[0])), Tint: i % 6}
		if a.Icon != "" {
			card.Image = htmltemplate.URL("data:image/jpeg;base64," + a.Icon)
		}
		if len(versions) > 0 && d.View == "discover" {
			card.URL = htmltemplate.URL(versions[0].ID.Origin() + "/")
		}
		for _, n := range versions {
			if n.Release < a.Release {
				card.Update = true
			}
		}
		if d.View == "updates" && !card.Update || !d.includeCategory(a.Category) || !strings.Contains(strings.ToLower(a.Name+" "+a.Description+" "+a.Publisher), strings.ToLower(d.Query)) {
			continue
		}
		d.Cards = append(d.Cards, card)
	}
}

func catalogError() string {
	return i18n.T("library.catalog_error", "Could not load or verify this catalogue or package. Try refreshing the catalogue.")
}

func (p *Page) loadCatalog(ds *docState, source *appcatalog.Source, req *catalogRequest) {
	ctx, cancel := context.WithTimeout(ds.ctx, 45*time.Second)
	loader := p.loader
	go func() {
		defer cancel()
		var pkg *widgets.Package
		var err error
		if req.entry.Digest == "" {
			err = source.Refresh(ctx, loader)
		} else {
			pkg, err = source.Package(ctx, loader, req.entry.Digest)
		}
		p.post("user-interaction", func() {
			if p.cur != ds || !ds.channelOK() || ds.ipage.catalog != req {
				return
			}
			req.busy, req.failed, req.pkg = false, err != nil, pkg
			ds.ipageRun(url.Values{"do": {"catalog-ready"}}, false, nil)
		})
	}()
}
