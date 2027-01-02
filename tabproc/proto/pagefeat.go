package proto

import (
	"browser/platform"
	"encoding/json"
)

// Feature messages never contain browser paths, preferences or dictionary data.
const MaxFeatureBytes = 96 << 10

func DecodeFeature(b []byte, v any) error {
	if len(b) > MaxFeatureBytes {
		return ErrBad
	}
	if json.Unmarshal(b, v) != nil {
		return ErrBad
	}
	return nil
}
func EncodeFeature(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil || len(b) > MaxFeatureBytes {
		return nil
	}
	return b
}

type Screen struct {
	Info platform.ScreenInfo
	OK   bool
}
type SpellQuery struct {
	Op         uint8
	Text, Lang string
	Max        int
}
type SpellResult struct {
	Ranges      [][2]int
	Suggestions []string
}
