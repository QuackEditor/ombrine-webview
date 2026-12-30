package broker

import (
	"net/url"
	"strings"

	"browser/internal/origin"
	"browser/netload"
)

// DocumentCookie is document.cookie for one of the tab's documents, as
// the engine computes it in one process (webapi getCookie): from the
// browser's record of the document, its ancestors and its top-level
// document. docURL is the URL the tab reports (history.pushState moves
// it within the origin): only its path is used, and only if it is of
// the record's origin. HttpOnly cookies are never included. "" for an
// unknown or opaque document, or one not served over HTTP(S).
func (n *Net) DocumentCookie(id DocID, docURL string) string {
	j, u, site, top, ok := n.cookieScope(id, docURL)
	if !ok {
		return ""
	}
	return j.DocumentCookieIn(u, site, top)
}

// SetDocumentCookie stores what one of the tab's documents assigned to
// document.cookie, scoped as DocumentCookie (a script never sets or
// replaces an HttpOnly cookie: netload's jar).
func (n *Net) SetDocumentCookie(id DocID, docURL, line string) {
	j, u, site, top, ok := n.cookieScope(id, docURL)
	if !ok {
		return
	}
	j.SetDocumentCookieIn(u, site, top, line)
}

// crossSite is a site for cookies that is cross-site with everything
// (webapi crossSiteForCookies).
func crossSite() *url.URL { return &url.URL{Scheme: "data", Opaque: "cross-site"} }

// cookieScope returns the jar, the document's URL, its site for cookies
// (the top-level URL if every ancestor is same-site with it, else
// cross-site) and its top-level URL (the cookie partition).
func (n *Net) cookieScope(id DocID, docURL string) (j *netload.CookieJar, u, site, top *url.URL, ok bool) {
	if n.Loader == nil || id == 0 || len(docURL) > 16384 {
		return nil, nil, nil, nil, false
	}
	j, _ = n.Loader.Jar.(*netload.CookieJar)
	d, found := n.Docs.Get(id)
	if j == nil || !found || d.Origin == "" || d.URL == nil {
		return nil, nil, nil, nil, false
	}
	switch strings.ToLower(d.URL.Scheme) {
	case "http", "https":
	default:
		return nil, nil, nil, nil, false
	}
	u = d.URL
	if c, err := url.Parse(docURL); err == nil && c.Host != "" && origin.FromURL(c).SameOrigin(origin.FromURL(d.URL)) {
		u = c
	}
	t, found := n.Docs.Get(d.Top)
	if !found {
		return nil, nil, nil, nil, false
	}
	top = t.URL
	if t.Origin == "" || top == nil {
		top = crossSite()
	}
	site = top
	for p, i := d, 0; p.Parent != 0; i++ {
		if i >= MaxDocs {
			return nil, nil, nil, nil, false
		}
		p, found = n.Docs.Get(p.Parent)
		if !found {
			return nil, nil, nil, nil, false
		}
		if p.Origin == "" || p.URL == nil || !netload.SameSite(p.URL, u) {
			site = crossSite()
		}
	}
	if t.Origin == "" {
		site = crossSite()
	}
	return j, u, site, top, true
}
