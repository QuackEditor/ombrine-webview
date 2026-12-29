package proto

import "browser/tabproc/wire"

// OpaqueClient asks the browser for an opaque record of a document the
// engine made opaque (a sandboxed frame without allow-same-origin, a
// data: frame, a CSP-sandboxed page): with ID, that record of the tab
// loses its origin in place; without, a new opaque record under Parent
// (a frame the browser fetched nothing for). Sandbox: the opacity
// passes to the document's frames (a sandbox, unlike data:). It can
// only lower authority.
type OpaqueClient struct {
	Parent, ID uint64
	Sandbox    bool
	URL        string // the frame's URL, for a new record (data:, about:)
}

// maxOpaqueURL bounds the URL kept for a new record (a longer data:
// URL is recorded as about:blank).
const maxOpaqueURL = 2048

func (o OpaqueClient) Encode() []byte {
	var w wire.Writer
	w.U64(o.Parent)
	w.U64(o.ID)
	w.Bool(o.Sandbox)
	u := o.URL
	if len(u) > maxOpaqueURL {
		u = ""
	}
	w.Str(u)
	return w.Out()
}

func DecodeOpaqueClient(b []byte) (OpaqueClient, error) {
	r := wire.NewReader(b)
	o := OpaqueClient{Parent: r.U64(), ID: r.U64(), Sandbox: r.Bool(), URL: r.Str(maxOpaqueURL)}
	if r.Done() != nil || o.Parent == 0 && o.ID == 0 {
		return OpaqueClient{}, ErrBad
	}
	return o, nil
}
