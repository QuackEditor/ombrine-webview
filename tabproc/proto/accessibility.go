package proto

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"unicode/utf8"

	"browser/a11y"
	"browser/internal/geom"
	"browser/tabproc/wire"
)

const MaxAXChars = 4096

// AXText is one text-geometry query. Op is "rects" or "offset".
type AXText struct {
	Session, Epoch uint64
	Node           a11y.NodeID
	Op             string
	Start, End     int
	X, Y           float64
}

// AXTextResult is the tab's answer. Rects has one entry per requested rune.
type AXTextResult struct {
	Rects  []geom.Rect
	Offset int
}

func (q AXText) Encode() []byte {
	if q.Session == 0 || (q.Op != "rects" && q.Op != "offset") || q.Start < 0 || q.End < q.Start || q.End-q.Start > MaxAXChars {
		return nil
	}
	if !axFloat(q.X) || !axFloat(q.Y) {
		return nil
	}
	b, err := json.Marshal(q)
	if err != nil || len(b) > 512 {
		return nil
	}
	return b
}

func DecodeAXText(b []byte) (AXText, error) {
	var q AXText
	bad := errors.New("invalid accessibility text query")
	if len(b) == 0 || len(b) > 512 || !utf8.Valid(b) {
		return q, bad
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || q.Encode() == nil {
		return AXText{}, bad
	}
	return q, nil
}

func (r AXTextResult) Encode() []byte {
	if len(r.Rects) > MaxAXChars || r.Offset < -1 || r.Offset > 1<<20 {
		return nil
	}
	for _, rc := range r.Rects {
		if !axFloat(rc.Min.X) || !axFloat(rc.Min.Y) || !axFloat(rc.Max.X) || !axFloat(rc.Max.Y) {
			return nil
		}
	}
	b, err := json.Marshal(r)
	if err != nil || len(b) > MaxAXMessage {
		return nil
	}
	return b
}

func DecodeAXTextResult(b []byte) (AXTextResult, error) {
	var r AXTextResult
	bad := errors.New("invalid accessibility text result")
	if len(b) == 0 || len(b) > MaxAXMessage || !utf8.Valid(b) {
		return r, bad
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || d.Decode(new(any)) != io.EOF || r.Encode() == nil {
		return AXTextResult{}, bad
	}
	return r, nil
}

func axFloat(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) <= 1e9
}

const (
	MaxAXNodes   = 4096
	MaxAXDepth   = 64
	MaxAXString  = 8192
	MaxAXMessage = wire.MaxMsg - 12
	MaxAXMemory  = 4 << 20
)

// AX carries a subscription, or an incremental update. Session is chosen by
// the browser; Epoch changes on each engine reset, preventing stale actions.
type AX struct {
	Session uint64
	Epoch   uint64
	Enabled bool
	Update  *a11y.Update
	Action  *a11y.Action
}

func axValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer:
		return v.IsNil() || axValue(v.Elem())
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !axValue(v.Field(i)) {
				return false
			}
		}
	case reflect.Slice:
		if v.Len() > MaxAXNodes {
			return false
		}
		for i := 0; i < v.Len(); i++ {
			if !axValue(v.Index(i)) {
				return false
			}
		}
	case reflect.String:
		return v.Len() <= MaxAXString && utf8.ValidString(v.String())
	case reflect.Float64:
		f := v.Float()
		return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) <= 1e9
	}
	return true
}
func (a AX) Encode() []byte {
	if !axValue(reflect.ValueOf(a)) {
		return nil
	}
	b, e := json.Marshal(a)
	if e != nil || len(b) > MaxAXMessage {
		return nil
	}
	return b
}
func DecodeAX(b []byte) (AX, error) {
	var a AX
	bad := errors.New("invalid accessibility message")
	if len(b) > MaxAXMessage || !utf8.Valid(b) {
		return a, bad
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF || !axValue(reflect.ValueOf(a)) || a.Session == 0 {
		return AX{}, bad
	}
	return a, nil
}
