package broker

// The cross-origin read policy the parent enforces on a tab's requests:
// a compromised tab skips any check made inside it, so what a document
// may read of another origin is decided here.
//
//   - Mode "cors" and "same-origin" requests run through secfetch in the
//     parent: the request origin is the client document's (never the
//     tab's word), the parent sends Origin, runs the CORS preflight (with
//     the profile's preflight cache) and the CORS check; a failed check
//     returns no response at all.
//   - Mode "no-cors" requests to another origin must be what a page can
//     send without CORS (GET, HEAD or POST, CORS-safelisted headers), and
//     their responses must pass the Cross-Origin-Resource-Policy check
//     (with the document's embedder policy) and the opaque-response
//     blocking below: a response a page can only embed (image, script,
//     style sheet, media, font) gets through, a document or data format
//     it has no use for (HTML, JSON, XML, PDF, archives, CSV...) does
//     not, as in Chromium's CORB/ORB. What gets through is still readable
//     by a compromised tab: the residual risk Chromium has too.
//   - Navigations are subject to frame policy and, for frames, the
//     parent document's COEP through the CORP navigation check.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"browser/contentblock"
	"browser/internal/coi"
	"browser/internal/framepolicy"
	"browser/internal/origin"
	"browser/internal/secfetch"
	"browser/netload"
)

// ErrBlocked: a cross-origin response the requesting document may not
// read (CORS, CORP or opaque-response blocking).
var ErrBlocked = errors.New("broker: cross-origin response blocked")

// The CORS-safelisted request-header checks are adapted from webapi
// (network_headers.go), the Fetch Standard's definitions.

func corsUnsafeByte(c byte) bool {
	return (c < 0x20 && c != '\t') || c == 0x7f || strings.IndexByte("\"():<>?@[\\]{}", c) >= 0
}

// corsSafelisted is Fetch's "CORS-safelisted request-header".
func corsSafelisted(name, value string) bool {
	if len(value) > 128 {
		return false
	}
	switch strings.ToLower(name) {
	case "accept":
		for i := 0; i < len(value); i++ {
			if corsUnsafeByte(value[i]) {
				return false
			}
		}
		return true
	case "accept-language", "content-language":
		for i := 0; i < len(value); i++ {
			c := value[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.IndexByte(" *,-.;=", c) >= 0) {
				return false
			}
		}
		return true
	case "content-type":
		for i := 0; i < len(value); i++ {
			if corsUnsafeByte(value[i]) {
				return false
			}
		}
		m, ok := netload.ParseMIMEType(value)
		if !ok {
			return false
		}
		switch m.Essence() {
		case "application/x-www-form-urlencoded", "multipart/form-data", "text/plain":
			return true
		}
		return false
	case "range":
		v, ok := strings.CutPrefix(value, "bytes=")
		if !ok {
			return false
		}
		first, last, ok := strings.Cut(v, "-")
		if !ok || first == "" || strings.Contains(last, "-") {
			return false
		}
		for _, part := range []string{first, last} {
			for j := 0; j < len(part); j++ {
				if part[j] < '0' || part[j] > '9' {
					return false
				}
			}
		}
		start, err := strconv.ParseUint(first, 10, 64)
		if err != nil {
			return false
		}
		if last != "" {
			end, err := strconv.ParseUint(last, 10, 64)
			if err != nil || start > end {
				return false
			}
		}
		return true
	}
	return false
}

// combinedHeaders groups field names case-insensitively before applying
// Fetch's header value length and syntax checks.
func combinedHeaders(h http.Header) http.Header {
	out := make(http.Header, len(h))
	for k, vs := range h {
		name := strings.ToLower(k)
		out[name] = append(out[name], vs...)
	}
	return out
}

// unsafeHeaderNames is Fetch's "CORS-unsafe request-header names": the
// lower-case names a CORS request must be preflighted for.
func unsafeHeaderNames(h http.Header) []string {
	var unsafe, safe []string
	size := 0
	for k, vs := range combinedHeaders(h) {
		name := strings.ToLower(k)
		v := strings.Join(vs, ", ")
		if !corsSafelisted(name, v) {
			unsafe = append(unsafe, name)
		} else {
			size += len(v)
			safe = append(safe, name)
		}
	}
	if size > 1024 {
		unsafe = append(unsafe, safe...)
	}
	return dedupSorted(unsafe)
}

func dedupSorted(s []string) []string {
	// a handful of names: insertion sort, then drop repeats
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// noCORSAllowed: what a page may send to another origin without CORS
// (Fetch: a no-cors request's method is CORS-safelisted and its headers
// are no-CORS-safelisted; Range as media elements send it).
func noCORSAllowed(method string, h http.Header, dest netload.Destination) bool {
	switch method {
	case "GET", "HEAD", "POST":
	default:
		return false
	}
	size := 0
	for k, vs := range combinedHeaders(h) {
		if k == "range" && (dest != netload.DestMedia || method != "GET" && method != "HEAD") {
			return false
		}
		v := strings.Join(vs, ", ")
		if !corsSafelisted(k, v) {
			return false
		}
		size += len(v)
		if size > 1024 {
			return false
		}
	}
	return true
}

// Opaque-response blocking, after Chromium's CORB with ORB's list of
// types that are never embeddable.

// neverEmbedded are MIME types no image, script, style sheet, media or
// font load can use: blocked without sniffing (ORB's "opaque-blocklisted
// never-sniffed" list).
var neverEmbedded = map[string]bool{
	"application/gzip": true, "application/x-gzip": true, "application/zip": true, "application/x-protobuf": true,
	"application/msexcel": true, "application/mspowerpoint": true, "application/msword": true, "application/msword-template": true,
	"application/pdf": true, "application/vnd.ces-quickpoint": true, "application/vnd.ces-quicksheet": true, "application/vnd.ces-quickword": true,
	"application/vnd.ms-excel": true, "application/vnd.ms-excel.sheet.macroenabled.12": true, "application/vnd.ms-powerpoint": true,
	"application/vnd.ms-powerpoint.presentation.macroenabled.12": true, "application/vnd.ms-word": true, "application/vnd.ms-word.document.12": true,
	"application/vnd.ms-word.document.macroenabled.12": true, "application/vnd.msword": true,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": true,
	"application/vnd.openxmlformats-officedocument.presentationml.template":     true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.template":      true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.template":   true,
	"application/vnd.presentation-openxml":                                      true, "application/vnd.presentation-openxmlm": true,
	"application/vnd.spreadsheet-openxml": true, "application/vnd.wordprocessing-openxml": true,
	"multipart/byteranges": true, "multipart/signed": true, "text/event-stream": true, "text/csv": true,
}

type protectedKind int

const (
	notProtected protectedKind = iota
	kindHTML
	kindXML
	kindJSON
	kindPlain
)

func protectedType(essence string) protectedKind {
	switch {
	case essence == "text/html":
		return kindHTML
	case essence == "image/svg+xml":
		return notProtected // an image
	case essence == "text/xml" || essence == "application/xml" || strings.HasSuffix(essence, "+xml"):
		return kindXML
	case essence == "application/json" || essence == "text/json" || essence == "text/x-json" || strings.HasSuffix(essence, "+json"):
		return kindJSON
	case embeddable(essence):
		return notProtected
	}
	// text/plain, untyped, application/octet-stream and any other type
	// a page has no use for embedding: sniffed (Chromium's ORB likewise
	// blocks JSON under an unknown type).
	return kindPlain
}

// embeddable: a type no-cors embedding has a use for, not sniffed.
func embeddable(essence string) bool {
	for _, p := range []string{"image/", "audio/", "video/", "font/"} {
		if strings.HasPrefix(essence, p) {
			return true
		}
	}
	switch essence {
	case "text/css", "application/wasm", "text/vtt", "application/ogg", "application/font-woff", "application/vnd.ms-fontobject", "application/x-font-ttf", "application/x-font-otf":
		return true
	}
	return secfetch.IsJavaScriptMIME(essence)
}

// blockOpaque reports whether a cross-origin no-cors response must not
// reach the tab. prefix is the start of its body.
func blockOpaque(resp *netload.Response, prefix []byte) bool {
	essence := ""
	if m, ok := netload.ExtractMIMEType(resp.Header.Values("Content-Type")); ok {
		essence = m.Essence()
	}
	if neverEmbedded[essence] {
		return true
	}
	kind := protectedType(essence)
	if kind == notProtected {
		return false
	}
	// A partial body may skip the start a sniffer needs (Range: bytes=1-
	// hides a JSON or HTML prefix): never for a protected type. Media
	// ranges keep working, also as application/octet-stream.
	if resp.Status == http.StatusPartialContent && essence != "application/octet-stream" {
		// Except application/octet-stream (video is served so): its
		// ranges are sniffed like whole bodies, which catches a range
		// from the start; later ranges stay readable (a known gap).
		return true
	}
	// nosniff: what is labelled HTML, XML, JSON or text/plain is never
	// embedded. Other types are only sniffed (octet-stream media).
	if resp.NoSniff && (kind != kindPlain || essence == "text/plain" || essence == "") {
		return true
	}
	p := prefix
	if len(p) > sniffLen {
		p = p[:sniffLen]
	}
	if parserBreaker(p) {
		return true
	}
	// Sniff known non-embeddable binary formats too, without rejecting
	// binary image, font or media bodies whose Content-Type is missing.
	return sniffHTML(p) || sniffXML(p) || sniffJSON(p) || neverEmbedded[netload.SniffMIMEValues(nil, false, skipSpace(p))]
}

func skipSpace(p []byte) []byte {
	p = bytes.TrimPrefix(p, []byte("\xef\xbb\xbf"))
	return bytes.TrimLeft(p, " \t\r\n\f")
}

// parserBreaker: a prefix sites put before JSON so that a script tag
// cannot run it; such a body is never a resource to embed.
func parserBreaker(p []byte) bool {
	p = skipSpace(p)
	for _, b := range []string{")]}'", "{}&&", "{} &&", "for(;;);", "for (;;);", "while(1);", "while (1);"} {
		if bytes.HasPrefix(p, []byte(b)) {
			return true
		}
	}
	return false
}

func sniffHTML(p []byte) bool {
	p = skipSpace(p)
	for _, sig := range []string{"<!doctype html", "<html", "<head", "<script", "<iframe", "<h1", "<div", "<font", "<table", "<a", "<style", "<title", "<b", "<body", "<br", "<p"} {
		if len(p) > len(sig) && bytes.EqualFold(p[:len(sig)], []byte(sig)) && strings.IndexByte(" \t\n\f\r>", p[len(sig)]) >= 0 {
			return true
		}
	}
	return bytes.HasPrefix(p, []byte("<!--"))
}

func sniffXML(p []byte) bool {
	p = skipSpace(p)
	return len(p) >= 5 && bytes.EqualFold(p[:5], []byte("<?xml"))
}

// sniffJSON matches an object with a string key ({ "key" :), which no
// script starts with (a bare array could be one).
func sniffJSON(p []byte) bool {
	p = skipSpace(p)
	if len(p) > 0 && p[0] == '[' {
		// A JSON array (a standalone script starting so would do
		// nothing; scripts with a script type are not sniffed).
		q := skipSpace(p[1:])
		if len(q) > 0 && (q[0] == ']' || q[0] == '{' || q[0] == '[' || q[0] == '"' || q[0] == '-' || q[0] >= '0' && q[0] <= '9' ||
			bytes.HasPrefix(q, []byte("true")) || bytes.HasPrefix(q, []byte("false")) || bytes.HasPrefix(q, []byte("null"))) {
			return true
		}
		return false
	}
	if len(p) == 0 || p[0] != '{' {
		return false
	}
	p = skipSpace(p[1:])
	if len(p) == 0 || p[0] != '"' {
		return false
	}
	for i := 1; i < len(p); i++ {
		switch p[i] {
		case '\\':
			i++
		case '"':
			rest := skipSpace(p[i+1:])
			return len(rest) > 0 && rest[0] == ':'
		case '\n', '\r':
			return false
		}
	}
	return false
}

// doSubresource fetches a request that is not a navigation, with the
// read policy above.
func (n *Net) doSubresource(ctx context.Context, r NetRequest, q netload.Request) (result *netload.Response, stream *netload.Stream, resultErr error) {
	// A tab can mislabel a script fetch as an image or fetch(). Also refuse
	// responses identified as JavaScript under the browser's current policy.
	defer func() {
		if result == nil {
			return
		}
		mime, _ := netload.ParseMIMEType(result.ContentType)
		if !mime.IsJavaScript() && !result.MIMEType.IsJavaScript() {
			return
		}
		d, ok := n.Docs.Get(r.Client)
		if ok && n.ScriptAllowed(d, result.URL, netload.DestScript) {
			return
		}
		if stream != nil {
			stream.Close()
		}
		result, stream, resultErr = nil, nil, netload.ErrBlockedByClient
	}()

	d, ok := n.Docs.Get(r.Client)
	if !ok {
		return nil, nil, ErrDenied
	}
	if !n.ScriptAllowed(d, q.URL, q.Dest) {
		return nil, nil, netload.ErrBlockedByClient
	}
	prevRedirect := q.CheckRedirect
	q.CheckRedirect = func(h *netload.RedirectHop) error {
		if !n.ScriptAllowed(d, h.URL, q.Dest) {
			return netload.ErrBlockedByClient
		}
		if prevRedirect != nil {
			return prevRedirect(h)
		}
		return nil
	}
	if d.BlockPage != nil {
		ctx = contentblock.WithPage(ctx, d.BlockPage)
	}
	o := origin.NewOpaque()
	if d.Origin != "" && !r.TaintedOrigin {
		o = origin.FromURL(d.URL)
	}
	q.Method = strings.ToUpper(q.Method)
	switch r.Mode {
	case "cors", "same-origin":
		mode := secfetch.CORS
		if r.Mode == "same-origin" {
			mode = secfetch.SameOrigin
		}
		cred := secfetch.CredSameOrigin
		switch q.Credentials {
		case netload.CredentialsOmit:
			cred = secfetch.CredOmit
		case netload.CredentialsInclude:
			cred = secfetch.CredInclude
		}
		resp, s, err := secfetch.FetchStream(ctx, n.Loader, secfetch.Request{
			URL: q.URL, Method: q.Method, Header: q.Header, Body: q.Body, Dest: q.Dest,
			Mode: mode, Credentials: cred, Redirect: q.Redirect, Origin: o,
			Initiator: q.Initiator, TopLevel: q.TopLevel, Referrer: q.Referrer, NoReferrer: q.NoReferrer,
			UnsafeHeaders: unsafeHeaderNames(q.Header), CrossSiteAncestor: q.CrossSiteAncestor, CheckRedirect: q.CheckRedirect,
		})
		if err != nil {
			if secfetch.IsPolicyError(err) {
				return nil, nil, ErrBlocked // the details (the server's CORS headers) stay here
			}
			return nil, nil, err
		}
		if resp.Response != nil {
			// A response from another origin, or after a redirect
			// through one, goes to the tab with what CORS exposes.
			cross := !origin.SameOriginURL(o, resp.Response.URL)
			for _, u := range resp.Response.URLList {
				cross = cross || !origin.SameOriginURL(o, u)
			}
			if cross {
				return corsView(resp.Response, cred == secfetch.CredInclude), s, nil
			}
		}
		return resp.Response, s, nil
	case "no-cors":
	default:
		return nil, nil, ErrDenied
	}
	same := origin.SameOriginURL(o, q.URL)
	if !same {
		if !noCORSAllowed(q.Method, q.Header, q.Dest) {
			return nil, nil, ErrDenied
		}
		if d.Embedder == coi.EmbedderCredentialless {
			q.Credentials = netload.CredentialsOmit
		}
	}
	// A redirect followed here may leave the document's origin: the
	// request must then be one a page may send there without CORS, and
	// credentialless keeps it from carrying credentials it already
	// carries (refused: netload cannot drop them mid-chain).
	pageHeader := q.Header.Clone() // before the browser's own headers below
	prevCheck := q.CheckRedirect
	q.CheckRedirect = func(h *netload.RedirectHop) error {
		if !coi.CheckCORP(coi.CORPCheck{Origin: o, Embedder: coi.EmbedderPolicy{Value: d.Embedder},
			URL: h.From, Header: h.Header, CredentialsIncluded: q.Credentials == netload.CredentialsInclude}).Allowed {
			return ErrBlocked
		}
		if !origin.SameOriginURL(o, h.URL) {
			m := strings.ToUpper(h.Method)
			if m == "" {
				m = q.Method
			}
			if !noCORSAllowed(m, pageHeader, q.Dest) {
				return ErrDenied
			}
			if d.Embedder == coi.EmbedderCredentialless && q.Credentials != netload.CredentialsOmit {
				return ErrBlocked
			}
		}
		if prevCheck != nil {
			return prevCheck(h)
		}
		return nil
	}
	if q.Method != "GET" && q.Method != "HEAD" {
		q.Header.Set("Origin", o.Serialize())
	}
	q.Header.Set("Sec-Fetch-Mode", "no-cors")
	if q.Redirect == netload.RedirectManual {
		// Followed here, hop by hop through CheckRedirect: a redirect
		// to another origin must not hand the tab its Location (an
		// opaque redirect shows nothing).
		q.Redirect = netload.RedirectFollow
	}
	resp, s, err := n.Loader.FetchStream(ctx, q)
	if err != nil || resp == nil {
		return resp, s, err
	}
	cross := !same || resp.URL != nil && !origin.SameOriginURL(o, resp.URL)
	for _, u := range resp.URLList {
		cross = cross || !origin.SameOriginURL(o, u)
	}
	if !cross {
		return resp, s, nil
	}
	block := func() (*netload.Response, *netload.Stream, error) {
		if s != nil {
			s.Close()
		}
		return nil, nil, ErrBlocked
	}
	v := coi.CheckCORP(coi.CORPCheck{Origin: o, Embedder: coi.EmbedderPolicy{Value: d.Embedder}, URL: resp.URL, Header: resp.Header,
		CredentialsIncluded: q.Credentials == netload.CredentialsInclude})
	if !v.Allowed {
		return block()
	}
	if resp.Status >= 300 && resp.Status < 400 {
		// A redirect not followed (too many): status only.
		if s != nil {
			s.Close()
		}
		v := opaqueView(resp)
		v.Header, v.Body = http.Header{}, nil
		return v, nil, nil
	}
	if s != nil && needsSniff(resp) {
		// The loader's prefix may be a few bytes only (enough for the
		// encoding): read what the decision needs before releasing the
		// stream. The bytes read stay the response's prefix.
		pre := append([]byte(nil), resp.Body...)
		for empty := 0; len(pre) < sniffLen && empty < 16; {
			b, err := s.Next()
			if len(b) == 0 && err == nil {
				empty++ // a stream that makes no progress ends the sniff
			}
			pre = append(pre, b...)
			if err == io.EOF {
				break
			}
			if err != nil {
				s.Close()
				return nil, nil, err
			}
		}
		resp.Body = pre
	}
	if blockOpaque(resp, resp.Body) {
		return block()
	}
	return opaqueView(resp), s, nil
}

// processingHeaders are the response headers the tab's engine needs to
// use a resource it may not read (decode, range requests, caching, an
// SVG image's policy), as in a Chromium renderer, which gets them and
// never exposes them to scripts. Other headers of a response from
// another origin are not the tab's (they may be private to the user's
// account there).
var processingHeaders = map[string]bool{
	"Content-Type": true, "Content-Length": true, "Content-Range": true, "Accept-Ranges": true,
	"Content-Language": true, "X-Content-Type-Options": true, "Cache-Control": true, "Expires": true,
	"Last-Modified": true, "Pragma": true, "Age": true, "Vary": true, "Timing-Allow-Origin": true,
	"Content-Security-Policy": true, "Cross-Origin-Resource-Policy": true,
}

// filterView returns a copy of resp whose headers are only those keep
// allows, whose redirect list is its final URL alone (the hops are the
// other server's business), and without status text (server-chosen).
func filterView(resp *netload.Response, keep func(string) bool) *netload.Response {
	v := *resp
	v.Header = http.Header{}
	for k, vs := range resp.Header {
		if ck := http.CanonicalHeaderKey(k); keep(ck) {
			v.Header[ck] = append([]string(nil), vs...)
		}
	}
	v.URLList = nil
	if resp.URL != nil {
		v.URLList = []*url.URL{copyURL(resp.URL)}
	}
	v.StatusText = ""
	return &v
}

// opaqueView is what a tab gets of a no-cors response from another
// origin: what its engine needs to use it.
func opaqueView(resp *netload.Response) *netload.Response {
	return filterView(resp, func(k string) bool { return processingHeaders[k] })
}

// corsView is what a tab gets of a CORS response from another origin:
// the CORS-safelisted and exposed headers (Access-Control-Expose-Headers;
// "*" only without credentials) and those its engine needs.
func corsView(resp *netload.Response, credentials bool) *netload.Response {
	exposed, all := map[string]bool{}, false
	for _, v := range resp.Header.Values("Access-Control-Expose-Headers") {
		for _, name := range strings.Split(v, ",") {
			name = strings.TrimSpace(name)
			if name == "*" && !credentials {
				all = true
			} else if name != "" {
				exposed[http.CanonicalHeaderKey(name)] = true
			}
		}
	}
	return filterView(resp, func(k string) bool {
		return processingHeaders[k] || exposed[k] || all && k != "Set-Cookie" && k != "Set-Cookie2" ||
			strings.HasPrefix(k, "Access-Control-")
	})
}

// sniffLen is how much of a body the blocking decision looks at.
const sniffLen = 1024

// needsSniff: blockOpaque would look at the body of resp.
func needsSniff(resp *netload.Response) bool {
	essence := ""
	if m, ok := netload.ExtractMIMEType(resp.Header.Values("Content-Type")); ok {
		essence = m.Essence()
	}
	k := protectedType(essence)
	if k == notProtected || neverEmbedded[essence] || resp.Status == http.StatusPartialContent && essence != "application/octet-stream" || len(resp.Body) >= sniffLen {
		return false
	}
	return !resp.NoSniff || k == kindPlain && essence != "text/plain" && essence != ""
}

// frameAllowed applies CORP under the parent's COEP, and
// X-Frame-Options and CSP frame-ancestors to a
// frame response, against the origins of the documents that would
// contain it (parent first). Unknown ancestors refuse.
// frameCORP: a frame response (or redirect) from u passes the CORP
// check of the parent's COEP.
func (n *Net) frameCORP(parent DocID, u *url.URL, h http.Header) bool {
	d, ok := n.Docs.Get(parent)
	if !ok {
		return false
	}
	o := origin.NewOpaque()
	if d.Origin != "" {
		o = origin.FromURL(d.URL)
	}
	return corpForFrame(d, o, u, h)
}

func corpForFrame(d Doc, o origin.Origin, u *url.URL, h http.Header) bool {
	return coi.CheckCORP(coi.CORPCheck{Origin: o, Embedder: coi.EmbedderPolicy{Value: d.Embedder},
		URL: u, Header: h, ForNavigation: true, CredentialsIncluded: true}).Allowed
}

func (n *Net) frameAllowed(resp *netload.Response, parent DocID) bool {
	var ancestors []origin.Origin
	for id, i := parent, 0; id != 0; i++ {
		d, ok := n.Docs.Get(id)
		if !ok || i >= MaxDocs {
			return false
		}
		o := origin.NewOpaque()
		if d.Origin != "" {
			o = origin.FromURL(d.URL)
		}
		if i == 0 && !corpForFrame(d, o, resp.URL, resp.Header) {
			return false
		}
		ancestors = append(ancestors, o)
		id = d.Parent
	}
	return framepolicy.Allowed(resp.Header, ancestors, resp.URL)
}
