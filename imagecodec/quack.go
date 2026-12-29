//go:build quack

package imagecodec

import "browser/imagecodec/internal/common"

func sniffAVIF([]byte) bool                                { return false }
func avifWorkingSet([]byte, common.Options) (int64, error) { return 0, ErrFormat }
