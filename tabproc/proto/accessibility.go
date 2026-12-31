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
	"browser/tabproc/wire"
)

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
