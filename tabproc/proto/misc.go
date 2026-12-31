package proto

import (
	"browser/engine"
	"browser/platform"
	"browser/tabproc/wire"
	"math"
)

const MaxMisc = wire.MaxMsg - 12
const MaxSelectedText = 64 << 10

// Misc is browser-initiated only. Doc is the broker epoch; Generation is the
// engine translation generation, which never grants browser authority.
type Misc struct {
	Op                  string
	Doc, Generation, ID uint64
	N, Chars            int
	Flag                bool
	Wheel               platform.WheelEvent
	Text                string
	Info                engine.TranslatePageInfo
	Batch               engine.TranslateBatch
	Translations        map[int]string
	Failed              []int
}

func (q Misc) valid() bool {
	if len(q.Op) > 16 || len(q.Text) > MaxSelectedText || len(q.Info.URL) > 16384 || len(q.Info.Lang) > 128 || len(q.Info.LangFrom) > 32 || len(q.Batch.Err) > 1024 || len(q.Batch.Blocks) > 200 || len(q.Translations) > 200 || len(q.Failed) > 200 {
		return false
	}
	n := len(q.Text) + len(q.Info.URL)
	for _, b := range q.Batch.Blocks {
		if len(b.Text) > 16000 {
			return false
		}
		n += len(b.Text)
	}
	for _, s := range q.Translations {
		if len(s) > 64256 {
			return false
		}
		n += len(s)
	}
	return n <= 64<<10
}
func EncodeMisc(q Misc) []byte {
	if !q.valid() {
		return nil
	}
	var w wire.Writer
	w.Str(q.Op)
	w.U64(q.Doc)
	w.U64(q.Generation)
	w.U64(q.ID)
	w.I64(int64(q.N))
	w.I64(int64(q.Chars))
	w.Bool(q.Flag)
	w.Bytes(EncodeInput(q.Wheel))
	w.Str(q.Text)
	i := q.Info
	w.U64(i.Doc)
	w.U64(i.Client)
	w.Str(i.URL)
	w.Bool(i.Allowed)
	w.Str(i.Lang)
	w.Str(i.LangFrom)
	w.Bool(i.Active)
	w.Bool(i.Original)
	w.Bool(i.Loaded)
	b := q.Batch
	w.U64(b.Doc)
	w.I64(int64(b.Pending))
	w.I64(int64(b.Done))
	w.I64(int64(b.Failed))
	w.Str(b.Err)
	w.U16(uint16(len(b.Blocks)))
	for _, b := range b.Blocks {
		w.I64(int64(b.ID))
		w.Str(b.Text)
		w.Bool(b.Plain)
		w.Bool(b.InView)
	}
	w.U16(uint16(len(q.Translations)))
	for id, s := range q.Translations {
		w.I64(int64(id))
		w.Str(s)
	}
	w.U16(uint16(len(q.Failed)))
	for _, id := range q.Failed {
		w.I64(int64(id))
	}
	bts := w.Out()
	if len(bts) > MaxMisc {
		return nil
	}
	return bts
}
func DecodeMisc(b []byte) (Misc, error) {
	var q Misc
	if len(b) == 0 || len(b) > MaxMisc {
		return q, ErrBad
	}
	r := wire.NewReader(b)
	q.Op = r.Str(16)
	q.Doc = r.U64()
	q.Generation = r.U64()
	q.ID = r.U64()
	q.N = int(r.I64())
	q.Chars = int(r.I64())
	q.Flag = r.Bool()
	ev, e := DecodeInput(r.Bytes(128))
	if e != nil {
		return q, ErrBad
	}
	var ok bool
	q.Wheel, ok = ev.(platform.WheelEvent)
	if !ok {
		return q, ErrBad
	}
	q.Text = r.Str(MaxSelectedText)
	i := &q.Info
	i.Doc = r.U64()
	i.Client = r.U64()
	i.URL = r.Str(16384)
	i.Allowed = r.Bool()
	i.Lang = r.Str(128)
	i.LangFrom = r.Str(32)
	i.Active = r.Bool()
	i.Original = r.Bool()
	i.Loaded = r.Bool()
	bt := &q.Batch
	bt.Doc = r.U64()
	bt.Pending = int(r.I64())
	bt.Done = int(r.I64())
	bt.Failed = int(r.I64())
	bt.Err = r.Str(1024)
	n := int(r.U16())
	if n > 200 {
		return q, ErrBad
	}
	for range n {
		bt.Blocks = append(bt.Blocks, engine.TranslateBlock{ID: int(r.I64()), Text: r.Str(16000), Plain: r.Bool(), InView: r.Bool()})
	}
	n = int(r.U16())
	if n > 200 {
		return q, ErrBad
	}
	if n > 0 {
		q.Translations = map[int]string{}
	}
	for range n {
		id := int(r.I64())
		q.Translations[id] = r.Str(64256)
	}
	n = int(r.U16())
	if n > 200 {
		return q, ErrBad
	}
	for range n {
		q.Failed = append(q.Failed, int(r.I64()))
	}
	if r.Done() != nil || !q.valid() || math.IsNaN(q.Wheel.DY) || math.IsNaN(q.Wheel.DX) {
		return Misc{}, ErrBad
	}
	return q, nil
}
