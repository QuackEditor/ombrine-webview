package proto

import (
	"strings"

	"browser/tabproc/wire"
)

// ChooseFiles asks the browser to show its file chooser for an
// <input type=file> (engine.FileChooserRequest): a stream call. The
// stream carries a FilesHead, then for each file a FileHead and Size
// bytes of data. An empty list: the user cancelled.
type ChooseFiles struct {
	Multiple, Directory bool
	Accept              []string
}

// File chooser limits (webapi.MaxInputFiles, webapi.MaxBlobSize).
const (
	MaxChosenFiles = 1000
	MaxChosenBytes = 512 << 20
	maxAccept      = 64
)

func (m ChooseFiles) Encode() []byte {
	var w wire.Writer
	w.Bool(m.Multiple)
	w.Bool(m.Directory)
	n := min(len(m.Accept), maxAccept)
	w.U32(uint32(n))
	for _, a := range m.Accept[:n] {
		w.Str(clip(a, 128))
	}
	return w.Out()
}

func DecodeChooseFiles(b []byte) (ChooseFiles, error) {
	r := wire.NewReader(b)
	m := ChooseFiles{Multiple: r.Bool(), Directory: r.Bool()}
	n := int(r.U32())
	if n > maxAccept {
		return ChooseFiles{}, ErrBad
	}
	for range n {
		a := r.Str(128)
		if strings.ContainsAny(a, "\x00\r\n") {
			return ChooseFiles{}, ErrBad
		}
		m.Accept = append(m.Accept, a)
	}
	if r.Done() != nil {
		return ChooseFiles{}, ErrBad
	}
	return m, nil
}

// FilesHead starts the stream: how many files follow.
type FilesHead struct{ N int }

func (m FilesHead) Encode() []byte {
	var w wire.Writer
	w.U32(uint32(m.N))
	return w.Out()
}

// FileHead describes a chosen file whose Size bytes follow.
type FileHead struct {
	Name, Type, RelativePath string
	Size                     int64
	ModUnixMilli             int64
}

// FileHeadLen bounds an encoded FileHead (a 4-byte length precedes it).
const FileHeadLen = 8 << 10

func (m FileHead) Encode() []byte {
	var w wire.Writer
	w.Str(clip(m.Name, 1024))
	w.Str(clip(m.Type, 256))
	w.Str(clip(m.RelativePath, 4096))
	w.I64(m.Size)
	w.I64(m.ModUnixMilli)
	return w.Out()
}

func DecodeFileHead(b []byte) (FileHead, error) {
	r := wire.NewReader(b)
	m := FileHead{Name: r.Str(1024), Type: r.Str(256), RelativePath: r.Str(4096), Size: r.I64(), ModUnixMilli: r.I64()}
	if r.Done() != nil || m.Size < 0 || m.Size > MaxChosenBytes || strings.ContainsAny(m.Name, "/\\\x00") {
		return FileHead{}, ErrBad
	}
	return m, nil
}
