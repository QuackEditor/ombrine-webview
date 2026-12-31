package proto

import "encoding/binary"

func EncodeHardwarePolicy(doc uint64) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, doc)
	return b
}
func DecodeHardwarePolicy(b []byte) (uint64, error) {
	if len(b) != 8 {
		return 0, ErrBad
	}
	id := binary.LittleEndian.Uint64(b)
	if id == 0 {
		return 0, ErrBad
	}
	return id, nil
}
func EncodeHardwareDecision(gpu, decode, encode bool) []byte {
	b := []byte{0}
	if gpu {
		b[0] |= 1
	}
	if decode {
		b[0] |= 2
	}
	if encode {
		b[0] |= 4
	}
	return b
}
func DecodeHardwareDecision(b []byte) (gpu, decode, encode bool, err error) {
	if len(b) != 1 || b[0]&^7 != 0 {
		return false, false, false, ErrBad
	}
	return b[0]&1 != 0, b[0]&2 != 0, b[0]&4 != 0, nil
}
