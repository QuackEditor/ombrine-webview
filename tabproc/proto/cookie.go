package proto

import "browser/tabproc/wire"

// DocCookie is document.cookie for one of the tab's documents
// (KCookieGet, KCookieSet). URL is the document's current URL (after
// history.pushState its path may differ from the committed one): the
// browser takes only its path from it, and only when it is of the
// document's own origin.
type DocCookie struct {
	Doc  uint64
	URL  string
	Line string // KCookieSet: the string the page assigned
}

const (
	// MaxCookieURL bounds the document URL sent (origin and path).
	MaxCookieURL = 16384
	// MaxCookieLine bounds an assigned string (twice a cookie's name and
	// value: the jar refuses anything longer anyway).
	MaxCookieLine = 8192
	// MaxCookieReply bounds the reply: cookies past it are left out
	// (whole ones, at a "; " boundary).
	MaxCookieReply = 96 << 10
)

func (c DocCookie) Encode() []byte {
	if len(c.URL) > MaxCookieURL || len(c.Line) > MaxCookieLine {
		return nil
	}
	var w wire.Writer
	w.U64(c.Doc)
	w.Str(c.URL)
	w.Str(c.Line)
	return w.Out()
}

func DecodeDocCookie(b []byte) (DocCookie, error) {
	r := wire.NewReader(b)
	c := DocCookie{Doc: r.U64(), URL: r.Str(MaxCookieURL), Line: r.Str(MaxCookieLine)}
	if r.Done() != nil || c.Doc == 0 {
		return DocCookie{}, ErrBad
	}
	return c, nil
}

// EncodeCookieReply encodes a KCookieGet reply, cut to MaxCookieReply
// at a cookie boundary.
func EncodeCookieReply(s string) []byte {
	if len(s) > MaxCookieReply {
		s = s[:MaxCookieReply]
		if i := lastSep(s); i >= 0 {
			s = s[:i]
		} else {
			s = ""
		}
	}
	var w wire.Writer
	w.Str(s)
	return w.Out()
}

func lastSep(s string) int {
	for i := len(s) - 2; i >= 0; i-- {
		if s[i] == ';' && s[i+1] == ' ' {
			return i
		}
	}
	return -1
}

func DecodeCookieReply(b []byte) (string, error) {
	r := wire.NewReader(b)
	s := r.Str(MaxCookieReply)
	if r.Done() != nil {
		return "", ErrBad
	}
	return s, nil
}
