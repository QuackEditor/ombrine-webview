package windows

import (
	"encoding/binary"
	"testing"
)

func TestParseRawMouse(t *testing.T) {
	for _, ptr := range []int{4, 8} {
		h := rawInputHeaderSize(ptr)
		b := make([]byte, h+rawMouseSize)
		binary.LittleEndian.PutUint32(b, rimTypeMouse)
		binary.LittleEndian.PutUint16(b[h:], mouseMoveAbsolute)
		binary.LittleEndian.PutUint32(b[h+12:], uint32(0xfffffff9)) // -7
		binary.LittleEndian.PutUint32(b[h+16:], 12)
		flags, x, y, ok := parseRawMouse(b, ptr)
		if !ok || flags != mouseMoveAbsolute || x != -7 || y != 12 {
			t.Errorf("ptr %d: %v %d %d %v", ptr, flags, x, y, ok)
		}
		if _, _, _, ok := parseRawMouse(b[:len(b)-1], ptr); ok {
			t.Errorf("ptr %d: short buffer accepted", ptr)
		}
		binary.LittleEndian.PutUint32(b, 1) // keyboard
		if _, _, _, ok := parseRawMouse(b, ptr); ok {
			t.Errorf("ptr %d: keyboard input taken as mouse", ptr)
		}
	}
	if _, _, _, ok := parseRawMouse(nil, 8); ok {
		t.Error("nil accepted")
	}
	if d := absDelta(0, 65535, 1920); d != 1920 {
		t.Errorf("absDelta %v", d)
	}
}
