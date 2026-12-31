package proto

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"syscall"

	"browser/netload"
	"browser/tabproc/wire"
)

// Network errors cross to the tab as the error text of a fetch stream
// (wire: an error is a string). The engine picks its error page and
// interstitials by the error's type (engine/nav.go, neterror.go):
// certificate errors, HTTPS-Only failures, $document blocks and threat
// warnings, secure DNS failures, DNS, refused, timed out, reset, too many
// redirects. EncodeNetError keeps that kind and the few fields the pages
// show; DecodeNetError rebuilds an error of the same kind. What the tab
// learns is what the page shows anyway. A tab can claim any kind for its
// own requests: it only changes the page the tab draws, and every
// "proceed" is checked by the browser against its own record (broker
// Net.TakeFailure).

// netErrPrefix marks an encoded error (any other text is a plain error).
const netErrPrefix = "\x00ombrine-neterr-1\x00"

// field limits: the text of an error is untrusted on both sides
const (
	maxErrText  = 1024
	maxErrField = 2048
)

// Error kinds.
const (
	errOther     = "other"
	errTLS       = "tls"
	errDNS       = "dns"
	errRefused   = "refused"
	errTimeout   = "timeout"
	errReset     = "reset"
	errRedirects = "redirects"
	errBlocked   = "blocked"
	errHTTPSOnly = "httpsonly"
	errSecureDNS = "securedns"
	errCanceled  = "canceled"
)

// EncodeNetError encodes err for the tab.
func EncodeNetError(err error) string {
	if err == nil {
		return ""
	}
	f := map[string]string{"msg": err.Error()}
	kind := errOther
	var he *netload.HTTPSOnlyError
	var be *netload.BlockedError
	var se *netload.SecureDNSError
	var dns *net.DNSError
	var ne net.Error
	switch {
	case errors.Is(err, context.Canceled):
		kind = errCanceled
	case errors.As(err, &he) && he.URL != nil:
		kind = errHTTPSOnly
		f["url"] = he.URL.String()
		if he.Err != nil {
			f["msg"] = he.Err.Error()
		}
	case errors.As(err, &be):
		kind = errBlocked
		if be.URL != nil {
			f["url"] = be.URL.String()
		}
		f["list"], f["tcat"], f["tlist"] = be.List, be.ThreatCategory, be.ThreatList
		if be.ThreatURL {
			f["turl"] = "1"
		}
	case errors.Is(err, netload.ErrBlockedByClient):
		kind = errBlocked
	case errors.As(err, &se):
		kind = errSecureDNS
		f["provider"] = se.Provider
		if se.Captive {
			f["captive"] = "1"
		}
		if se.Err != nil {
			f["msg"] = se.Err.Error()
		}
	case netload.IsTLSError(err):
		kind = errTLS
	case errors.As(err, &dns) && dns.IsNotFound:
		kind = errDNS
		f["name"] = dns.Name
	case errors.Is(err, syscall.ECONNREFUSED):
		kind = errRefused
	case errors.Is(err, netload.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout():
		kind = errTimeout
	case errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED):
		kind = errReset
	case errors.Is(err, netload.ErrTooManyRedirects):
		kind = errRedirects
	}
	var w wire.Writer
	w.Str(kind)
	w.U32(uint32(len(f)))
	for _, k := range []string{"msg", "url", "list", "tcat", "tlist", "turl", "provider", "captive", "name"} {
		if v, ok := f[k]; ok {
			w.Str(k)
			w.Str(clipErr(v, maxErrField))
		}
	}
	return netErrPrefix + string(w.Out())
}

func clipErr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// DecodeNetError rebuilds the error a fetch stream ended with: err itself
// when it is not an encoded network error.
func DecodeNetError(err error) error {
	if err == nil {
		return nil
	}
	s, ok := strings.CutPrefix(err.Error(), netErrPrefix)
	if !ok {
		return err
	}
	r := wire.NewReader([]byte(s))
	kind := r.Str(32)
	n := int(r.U32())
	if n > 16 {
		return errors.New("tab: bad network error")
	}
	f := map[string]string{}
	for range n {
		k := r.Str(32)
		f[k] = r.Str(maxErrField)
	}
	if r.Done() != nil {
		return errors.New("tab: bad network error")
	}
	msg := clipErr(f["msg"], maxErrText)
	if msg == "" {
		msg = "network error"
	}
	plain := errors.New(msg)
	parse := func() *url.URL {
		u, err := url.Parse(f["url"])
		if err != nil || f["url"] == "" {
			return nil
		}
		return u
	}
	switch kind {
	case errCanceled:
		return fmt.Errorf("%s: %w", msg, context.Canceled)
	case errHTTPSOnly:
		if u := parse(); u != nil && strings.EqualFold(u.Scheme, "http") {
			return &netload.HTTPSOnlyError{URL: u, Err: plain}
		}
	case errBlocked:
		be := &netload.BlockedError{URL: parse(), List: f["list"], ThreatList: f["tlist"], ThreatURL: f["turl"] == "1"}
		switch f["tcat"] {
		case "", "phishing", "malware":
			be.ThreatCategory = f["tcat"]
		}
		return be
	case errSecureDNS:
		return &netload.SecureDNSError{Provider: f["provider"], Captive: f["captive"] == "1", Err: plain}
	case errTLS:
		return &netload.TLSError{Err: plain}
	case errDNS:
		return &net.DNSError{Err: msg, Name: f["name"], IsNotFound: true}
	case errRefused:
		return fmt.Errorf("%s: %w", msg, syscall.ECONNREFUSED)
	case errTimeout:
		return fmt.Errorf("%s: %w", msg, netload.ErrTimeout)
	case errReset:
		return fmt.Errorf("%s: %w", msg, syscall.ECONNRESET)
	case errRedirects:
		return fmt.Errorf("%s: %w", msg, netload.ErrTooManyRedirects)
	}
	return plain
}

// Proceed asks the browser to let a navigation past one of the engine's
// interstitials: Kind is broker.FailHTTPSOnly or FailBlocked, URL the URL
// of the failure (Failure.URL).
type Proceed struct {
	Kind string
	URL  string
}

// EncodeProceed encodes p.
func EncodeProceed(p Proceed) []byte {
	var w wire.Writer
	w.Str(p.Kind)
	w.Str(p.URL)
	return w.Out()
}

// DecodeProceed decodes a Proceed.
func DecodeProceed(b []byte) (Proceed, error) {
	r := wire.NewReader(b)
	p := Proceed{Kind: r.Str(32), URL: r.Str(maxURL)}
	if r.Done() != nil {
		return Proceed{}, ErrBad
	}
	return p, nil
}
