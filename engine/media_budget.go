//go:build !quack

package engine

import (
	"browser/internal/iosenv"
	"browser/media/codec/video/hw"
	"browser/media/mse"
	"strconv"
)

func setVideoAccountant()       { hw.SetAccountant(hwImageBudget{}) }
func setMediaLimits(phys int64) { mse.SetMemoryLimits(mseBudgets(phys)) }

// hwImageBudget charges OS/hardware-decoded video surfaces
// (media/codec/video/hw) against the process-wide decoded-image budget.
type hwImageBudget struct{}

func (hwImageBudget) Charge(n int64) bool {
	if n <= 0 {
		return true
	}
	lim := procImageBudget.Load()
	if n > lim {
		return false
	}
	if procImageBytes.Add(n) > lim {
		procImageBytes.Add(-n)
		return false
	}
	return true
}

func (hwImageBudget) Release(n int64) {
	if n <= 0 {
		return
	}
	procImageBytes.Add(-n)
}

// mseBudgets returns the page budget and process ceiling of the coded
// media that MSE SourceBuffers hold (media/mse budget.go) for a machine
// with phys bytes of memory (0: unknown: 512 MiB and 1 GiB): a
// sixteenth of memory per page, between 256 MiB (one 150 MB video and
// one 12 MB audio SourceBuffer at Chromium's quotas, with room for a
// second player) and 1 GiB, and an eighth for the process, between
// 384 MiB and 4 GiB (256 MiB and 384 MiB on 32-bit).
func mseBudgets(phys int64) (page, process int64) {
	if iosenv.Active() && phys > 0 {
		proc := min(max(32<<20, phys/6), 512<<20)
		if cap := phys / 4; proc > cap {
			proc = max(cap, 1<<20)
		}
		page := max(proc*2/3, 1<<20)
		return page, proc
	}
	if strconv.IntSize == 32 {
		return 256 << 20, 384 << 20
	}
	if phys <= 0 {
		return mse.DefaultPageBudget, mse.DefaultProcessBudget
	}
	return min(max(256<<20, phys/16), 1<<30), min(max(384<<20, phys/8), 4<<30)
}
