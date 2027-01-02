package engine

import "net/url"

// RefreshDocumentRules refreshes matched cosmetic rules and user styles in
// remote documents after the browser's filter engine changes. Scriptlets and
// scripting policy are chosen at document creation, as on the local path.
func (p *Page) RefreshDocumentRules() {
	if p.cfg.DocumentRules == nil {
		return
	}
	p.post("contentblock", func() {
		for _, ds := range p.allDocs() {
			if ds.cb.remote == nil {
				continue
			}
			var parentURL *url.URL
			if ds.parent != nil {
				parentURL = ds.parent.url
			}
			r := p.cfg.DocumentRules(ds.url, parentURL)
			if r == nil {
				continue
			}
			ds.cb.remote = r
			ds.cb.page = r.DocumentPage()
			ds.cbRefresh(nil)
		}
	})
}
