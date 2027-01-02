package tab

import (
	"strconv"

	"browser/engine"
	"browser/profile"
	"browser/tabproc/proto"
)

// remoteSessionStorage shares the document's event stream with localStorage,
// but mutations select the browser tab's session area.
type remoteSessionStorage struct{ *remoteStorage }

func (t *tab) sessionStorage(client uint64) engine.StorageArea {
	if a := t.storageFor(client); a != nil {
		return &remoteSessionStorage{a}
	}
	return nil
}
func (a *remoteSessionStorage) Len() int {
	b, _ := a.call(proto.SessionLen, 0, "", nil)
	n, _ := strconv.Atoi(string(b))
	return n
}
func (a *remoteSessionStorage) Key(i int) (string, bool) {
	b, err := a.call(proto.SessionKey, 0, strconv.Itoa(i), nil)
	return string(b), err == nil
}
func (a *remoteSessionStorage) Get(k string) (string, bool) {
	b, err := a.call(proto.SessionGet, 0, k, nil)
	return string(b), err == nil
}
func (a *remoteSessionStorage) Set(k, v string) error { _, _, err := a.Swap(k, v); return err }
func (a *remoteSessionStorage) Swap(k, v string) (string, bool, error) {
	b, err := a.call(proto.SessionSet, 0, k, []byte(v))
	if err != nil {
		return "", false, err
	}
	if len(b) == 0 {
		return "", false, profile.ErrQuotaExceeded
	}
	return string(b[1:]), b[0] == 1, nil
}
func (a *remoteSessionStorage) Remove(k string) { a.Take(k) }
func (a *remoteSessionStorage) Take(k string) (string, bool) {
	b, err := a.call(proto.SessionRemove, 0, k, nil)
	if err != nil || len(b) == 0 {
		return "", false
	}
	return string(b[1:]), b[0] == 1
}
func (a *remoteSessionStorage) Clear() { a.ClearAll() }
func (a *remoteSessionStorage) ClearAll() bool {
	b, err := a.call(proto.SessionClear, 0, "", nil)
	return err == nil && len(b) == 1 && b[0] == 1
}
