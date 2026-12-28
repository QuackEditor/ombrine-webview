package windows

import "encoding/binary"

// Portable part of pointer lock (pointerlock_windows.go): decoding the
// RAWINPUT of a mouse that GetRawInputData returns.
//
//	RAWINPUTHEADER: DWORD dwType, DWORD dwSize, HANDLE hDevice, WPARAM wParam
//	RAWMOUSE:       USHORT usFlags, (2 bytes padding), USHORT usButtonFlags,
//	                USHORT usButtonData, ULONG ulRawButtons, LONG lLastX,
//	                LONG lLastY, ULONG ulExtraInformation

const (
	rimTypeMouse        = 0
	mouseMoveAbsolute   = 0x01
	mouseVirtualDesktop = 0x02
	rawMouseSize        = 24
)

// rawInputHeaderSize is the size of RAWINPUTHEADER for a pointer size.
func rawInputHeaderSize(ptrSize int) int { return 8 + 2*ptrSize }

// parseRawMouse decodes a mouse RAWINPUT; ok is false for another device
// type or a short buffer.
func parseRawMouse(b []byte, ptrSize int) (flags uint16, x, y int32, ok bool) {
	h := rawInputHeaderSize(ptrSize)
	if len(b) < h+rawMouseSize || binary.LittleEndian.Uint32(b) != rimTypeMouse {
		return 0, 0, 0, false
	}
	m := b[h:]
	return binary.LittleEndian.Uint16(m), int32(binary.LittleEndian.Uint32(m[12:])), int32(binary.LittleEndian.Uint32(m[16:])), true
}

// absDelta converts the change between two absolute raw positions
// (normalized to 0..65535 across a screen of size px) to pixels.
func absDelta(prev, cur int32, px int) float64 {
	return float64(cur-prev) * float64(px) / 65535
}
