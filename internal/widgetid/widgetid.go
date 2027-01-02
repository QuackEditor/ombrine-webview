// Package widgetid defines the identity of a widget (docs/widgets.md):
// the app: URL scheme and the ID that is its host. Every layer that
// sees a widget URL (the URL parser, origins, storage keys, permissions,
// the broker) validates IDs with this package, so they all agree on what
// a widget ID is.
//
// Two kinds of ID, told apart by their length:
//
//   - local widgets (made or imported): 26 characters of the RFC 4648
//     base32 alphabet in lower case (a-z, 2-7), 130 random bits;
//   - library widgets: "s" and 32 characters of the same alphabet, the
//     first 160 bits of SHA-256("ombrine-widgets:" + short name).
//
// An ID never changes: the widget's data is keyed by it.
package widgetid

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
)

// Scheme is the URL scheme of widgets.
const Scheme = "app"

const (
	localLen   = 26
	libraryLen = 33

	// MinShortName and MaxShortName bound a library short name.
	MinShortName = 3
	MaxShortName = 30

	libraryPrefix = "ombrine-widgets:"
)

var enc = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// ID is a validated widget ID. The zero ID is invalid.
type ID string

func alphabet(c byte) bool { return c >= 'a' && c <= 'z' || c >= '2' && c <= '7' }

// Valid reports whether s is a widget ID, exactly as it must appear in a
// URL host: lower case, nothing else around it.
func Valid(s string) bool {
	switch len(s) {
	case localLen:
	case libraryLen:
		if s[0] != 's' {
			return false
		}
	default:
		return false
	}
	for i := 0; i < len(s); i++ {
		if !alphabet(s[i]) {
			return false
		}
	}
	return true
}

// Parse returns s as an ID if it is valid.
func Parse(s string) (ID, bool) {
	if !Valid(s) {
		return "", false
	}
	return ID(s), true
}

// NewLocal returns a fresh random local ID.
func NewLocal() ID {
	var b [17]byte // 136 bits; the first 26 characters carry 130 of them
	if _, err := rand.Read(b[:]); err != nil {
		panic("widgetid: no randomness: " + err.Error())
	}
	return ID(enc.EncodeToString(b[:])[:localLen])
}

// ValidShortName reports whether s is a library short name: 3 to 30
// characters of a-z, 0-9 and single hyphens, starting with a letter and
// ending with a letter or digit.
func ValidShortName(s string) bool {
	if len(s) < MinShortName || len(s) > MaxShortName {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' || s[len(s)-1] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-':
			if s[i-1] == '-' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// FromShortName returns the library ID of a short name.
func FromShortName(name string) (ID, bool) {
	if !ValidShortName(name) {
		return "", false
	}
	sum := sha256.Sum256([]byte(libraryPrefix + name))
	return ID("s" + enc.EncodeToString(sum[:20])), true
}

// Valid reports whether id is a valid ID (the zero ID is not).
func (id ID) Valid() bool { return Valid(string(id)) }

// Library reports whether id is a library widget's ID.
func (id ID) Library() bool { return len(id) == libraryLen && Valid(string(id)) }

// Origin returns the serialized origin of the widget, app://<id>.
func (id ID) Origin() string { return Scheme + "://" + string(id) }

// String returns the ID.
func (id ID) String() string { return string(id) }
