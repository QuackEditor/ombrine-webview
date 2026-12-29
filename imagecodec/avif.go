//go:build !quack

package imagecodec

import "browser/imagecodec/internal/avif"

func init() {
	codecs[FormatAVIF] = codec{avif.DecodeConfig, avif.Decode, avif.DecodeAll, avif.Orientation}
}

var sniffAVIF = avif.Sniff
var avifWorkingSet = avif.WorkingSet
