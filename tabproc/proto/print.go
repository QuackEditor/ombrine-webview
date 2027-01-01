package proto

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"unicode/utf8"

	"browser/engine"
)

const (
	MaxPrintPDF     = 64 << 20
	MaxPrintSave    = 64 << 20
	MaxPrintPreview = 500       // ui.printMaxPages
	MaxPreviewBytes = 192 << 20 // engine.maxPreviewBytes
	MaxPrintPixels  = 8 << 20
	// MaxPrintJSON bounds the JSON head of a print, preview or save
	// stream. It has to hold what an honest document produces: a save of
	// 1,500 resources with 255-byte names (about 450 KiB), and a print's
	// Selected list with every page index of a long document (about 7 bytes
	// a page).
	MaxPrintJSON = 1 << 20
)

// PrintReq is a browser print or save request. The tab treats it as untrusted.
type PrintReq struct {
	Op       string
	Settings engine.PrintSettings
	Scale    float64
	MaxPages int
	Save     engine.SaveOptions
}

func (q PrintReq) Encode() []byte {
	if !validPrintReq(q) {
		return nil
	}
	b, err := json.Marshal(q)
	if err != nil || len(b) > MaxPrintJSON {
		return nil
	}
	return b
}

func DecodePrintReq(b []byte) (PrintReq, error) {
	var q PrintReq
	bad := errors.New("invalid print request")
	if len(b) == 0 || len(b) > MaxPrintJSON || !utf8.Valid(b) || json.Unmarshal(b, &q) != nil || !validPrintReq(q) {
		return PrintReq{}, bad
	}
	return q, nil
}

func validPrintReq(q PrintReq) bool {
	switch q.Op {
	case "begin", "end", "pdf", "preview", "save":
	default:
		return false
	}
	s := q.Settings
	for _, f := range []float64{s.PaperWidth, s.PaperHeight, s.MarginTop, s.MarginRight, s.MarginBottom, s.MarginLeft, s.Scale, q.Scale} {
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 1e5 {
			return false
		}
	}
	if len(s.PageRanges) > 256 || q.MaxPages < 0 || q.MaxPages > MaxPrintPreview {
		return false
	}
	if q.Save.Format < engine.SaveMHTML || q.Save.Format > engine.SaveText || len(q.Save.Folder) > 64 || q.Save.MaxBytes < 0 || q.Save.MaxBytes > MaxPrintSave {
		return false
	}
	for _, c := range q.Save.Folder {
		if c == '/' || c == '\\' || c == 0 {
			return false
		}
	}
	return true
}

func EncodePrintHead(info []byte) []byte {
	if len(info) > MaxPrintJSON {
		return nil
	}
	b := make([]byte, 4+len(info))
	binary.LittleEndian.PutUint32(b, uint32(len(info)))
	copy(b[4:], info)
	return b
}
