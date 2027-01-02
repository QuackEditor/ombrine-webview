package proto

import "browser/tabproc/wire"

// Upload is a piece of a request body too large for the request message
// (over InlineBody): the tab sends the pieces in order under an ID of its
// choosing, Last on the final one, then the request names the ID
// (broker.NetRequest.Upload).
type Upload struct {
	ID   uint64
	Data []byte
	Last bool
}

// Upload limits.
const (
	// InlineBody: larger request bodies are sent ahead as uploads.
	InlineBody = 64 << 10
	// MaxUploadPiece bounds one piece (it fits a message with room).
	MaxUploadPiece = 96 << 10
)

func (m Upload) Encode() []byte {
	if len(m.Data) > MaxUploadPiece {
		return nil
	}
	var w wire.Writer
	w.U64(m.ID)
	w.Bytes(m.Data)
	w.Bool(m.Last)
	return w.Out()
}

func DecodeUpload(b []byte) (Upload, error) {
	r := wire.NewReader(b)
	m := Upload{ID: r.U64(), Data: r.Bytes(MaxUploadPiece), Last: r.Bool()}
	if r.Done() != nil || m.ID == 0 {
		return Upload{}, ErrBad
	}
	return m, nil
}
