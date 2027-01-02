package proto

import "encoding/json"

const MaxPrivacyBytes = 32 << 20

// DecodePrivacy bounds allocation before JSON decoding; collection-specific
// validation belongs to the receiver. These messages carry no persistence ops.
func DecodePrivacy(b []byte, v any) error {
	if len(b) > MaxPrivacyBytes {
		return ErrBad
	}
	if err := json.Unmarshal(b, v); err != nil {
		return ErrBad
	}
	return nil
}
func EncodePrivacy(v any) []byte {
	b, _ := json.Marshal(v)
	if len(b) > MaxPrivacyBytes {
		return nil
	}
	return b
}

type PrivacyQuery struct{ URL, ParentURL string }
type PrivacyState struct {
	URL           string
	Tier          uint8
	Scripts       int
	Known, Needed bool
}
type Pick struct {
	Op     string
	X, Y   int
	Filter string
	Hide   bool
}
