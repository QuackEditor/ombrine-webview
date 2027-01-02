package proto

import (
	"browser/internal/storageipc"
	"browser/profile"
	"browser/tabproc/wire"
	"encoding/binary"
	"errors"
)

const (
	StorageWatch = 10 + iota
	ChannelOpen
	ChannelSend
	ChannelClose
	LockRequest
	LockCancel
	LockQuery
	SessionWatch
	SessionLen
	SessionKey
	SessionGet
	SessionSet
	SessionRemove
	SessionClear
	BucketCall
	BucketEvent
)
const MaxCoordination = 128
const MaxCoordinationMessage = 1 << 20

// StorageRequest contains no origin, partition or namespace claims.
type StorageRequest struct {
	Client, Token uint64
	Op            byte
	Key           string
	Data          []byte
}

func storageBytes(b, v []byte) []byte {
	b = binary.AppendUvarint(b, uint64(len(v)))
	return append(b, v...)
}
func (q StorageRequest) Encode() []byte {
	b := binary.LittleEndian.AppendUint64(nil, q.Client)
	b = binary.LittleEndian.AppendUint64(b, q.Token)
	b = append(b, q.Op)
	b = storageBytes(b, []byte(q.Key))
	return storageBytes(b, q.Data)
}
func DecodeStorageRequest(b []byte) (StorageRequest, error) {
	if len(b) > 17 && b[16] == BucketCall && len(b) > storageipc.MaxBytes+64 {
		return StorageRequest{}, errors.New("bucket request too large")
	}
	if len(b) > profile.MaxStorageBytes+1024 {
		return StorageRequest{}, errors.New("storage request too large")
	}
	r := wire.NewReader(b)
	q := StorageRequest{Client: r.U64(), Token: r.U64(), Op: r.U8(), Key: r.Str(16 << 20), Data: r.Bytes(16 << 20)}
	return q, r.Done()
}

type StorageEvent struct {
	Token uint64
	Kind  byte
	Data  []byte
}

func (q StorageEvent) Encode() []byte {
	b := binary.LittleEndian.AppendUint64(nil, q.Token)
	b = append(b, q.Kind)
	return storageBytes(b, q.Data)
}
func DecodeStorageEvent(b []byte) (StorageEvent, error) {
	r := wire.NewReader(b)
	q := StorageEvent{Token: r.U64(), Kind: r.U8(), Data: r.Bytes(33 << 20)}
	return q, r.Done()
}

// Storage changes use byte strings so lone UTF-16 surrogates survive the IPC.
func EncodeStorageChange(c profile.StorageChange) []byte {
	var b []byte
	for _, v := range []string{c.Key, c.OldValue, c.NewValue, c.URL} {
		b = storageBytes(b, []byte(v))
	}
	for _, v := range []bool{c.KeyNull, c.OldNull, c.NewNull} {
		if v {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	}
	return b
}
func DecodeStorageChange(b []byte) (profile.StorageChange, error) {
	r := wire.NewReader(b)
	c := profile.StorageChange{Key: r.Str(16 << 20), OldValue: r.Str(16 << 20), NewValue: r.Str(16 << 20), URL: r.Str(1 << 20), KeyNull: r.Bool(), OldNull: r.Bool(), NewNull: r.Bool()}
	return c, r.Done()
}
