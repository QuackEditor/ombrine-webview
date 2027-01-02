package tab

import (
	"context"
	"encoding/binary"
	"io"
	"strconv"
	"time"

	"browser/profile"
	"browser/tabproc/proto"
	"browser/tabproc/wire"
)

type widgetStorage struct {
	t      *tab
	client uint64
}

func (a widgetStorage) call(op byte, key, value string) (string, bool) {
	if len(key)+len(value) > profile.MaxStorageBytes {
		return "", false
	}
	a.t.storageMu.Lock()
	defer a.t.storageMu.Unlock()
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(key)))
	b = append(b, key...)
	b = append(b, value...)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for first := true; ; first = false {
		n := min(len(b), proto.StorageChunk)
		var w wire.Writer
		w.U64(a.client)
		w.U8(op)
		w.Bool(first)
		w.Bool(n == len(b))
		w.Bytes(b[:n])
		if n < len(b) {
			if _, err := a.t.mux.Call(ctx, proto.KWidgetStorage, w.Out()); err != nil {
				return "", false
			}
			b = b[n:]
			continue
		}
		_, body, err := a.t.mux.CallStream(ctx, proto.KWidgetStorage, w.Out())
		if err != nil || body == nil {
			return "", false
		}
		defer body.Close()
		data, err := io.ReadAll(io.LimitReader(body, profile.MaxStorageBytes+2))
		if err != nil || len(data) == 0 || len(data) > profile.MaxStorageBytes+1 || data[0] != 1 {
			return "", false
		}
		return string(data[1:]), true
	}
}
func (a widgetStorage) Len() int {
	v, _ := a.call(proto.StorageLen, "", "")
	n, _ := strconv.Atoi(v)
	return n
}
func (a widgetStorage) Key(i int) (string, bool) {
	return a.call(proto.StorageKey, strconv.Itoa(i), "")
}
func (a widgetStorage) Get(k string) (string, bool) { return a.call(proto.StorageGet, k, "") }
func (a widgetStorage) Set(k, v string) error {
	if _, ok := a.call(proto.StorageSet, k, v); !ok {
		return profile.ErrQuotaExceeded
	}
	return nil
}
func (a widgetStorage) Remove(k string) { a.call(proto.StorageRemove, k, "") }
func (a widgetStorage) Clear()          { a.call(proto.StorageClear, "", "") }
