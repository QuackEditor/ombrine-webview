package proto

import (
	"browser/tabproc/wire"
	"time"
)

// Lifecycle is sampled only when the browser asks. Values are claims, never
// contributions to the browser process's memory pressure.
type Lifecycle struct {
	Busy                time.Duration
	Weight              int64
	MayPrompt           bool
	Pressure, HardLimit bool
}

func (v Lifecycle) Encode() []byte {
	var w wire.Writer
	w.I64(int64(v.Busy))
	w.I64(v.Weight)
	w.Bool(v.MayPrompt)
	w.Bool(v.Pressure)
	w.Bool(v.HardLimit)
	return w.Out()
}
func DecodeLifecycle(b []byte) (Lifecycle, error) {
	r := wire.NewReader(b)
	v := Lifecycle{time.Duration(r.I64()), r.I64(), r.Bool(), r.Bool(), r.Bool()}
	if r.Done() != nil || v.Busy < 0 || v.Busy > 24*time.Hour || v.Weight < 0 || v.Weight > 1<<44 {
		return Lifecycle{}, ErrBad
	}
	return v, nil
}

type DiscardSnapshot struct {
	URL              string
	ScrollX, ScrollY float64
}

func (v DiscardSnapshot) Encode() []byte {
	var w wire.Writer
	w.Str(clip(v.URL, maxURL))
	w.F64(v.ScrollX)
	w.F64(v.ScrollY)
	return w.Out()
}
func DecodeDiscardSnapshot(b []byte) (DiscardSnapshot, error) {
	r := wire.NewReader(b)
	v := DiscardSnapshot{r.Str(maxURL), r.F64(), r.F64()}
	if r.Done() != nil || v.URL == "" || !(v.ScrollX >= 0 && v.ScrollX <= 1e9 && v.ScrollY >= 0 && v.ScrollY <= 1e9) {
		return DiscardSnapshot{}, ErrBad
	}
	return v, nil
}
