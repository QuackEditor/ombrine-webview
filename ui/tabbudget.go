package ui

import (
	"sync"
	"time"
	"weak"

	"browser/internal/androidenv"
	"browser/internal/gctune"
)

// Tab process memory budget: the process cap (docs/tab-isolation.md).
//
// Each tab process is measured from the OS (host.Tab.ProcessMemory:
// private resident memory, which the tab cannot understate). When the
// tab processes of all windows together pass the budget, the least
// recently used background tab of any window is discarded as the Memory
// Saver does (discard.go: its protections apply, so a tab playing audio
// or with typed form text stays; Memory Saver need not be on). It keeps
// its snapshot and reloads when shown. At most one discard per
// tabBudgetCooldown, so the measurement can follow. Windows post their
// total and their oldest candidate to a shared table; the window holding
// the oldest candidate acts.
//
// Where the OS gives no measurement (Windows, macOS for now), the budget
// does nothing; the per-window live tab target (liveTabTarget) and the
// memory governor still apply.

var (
	tabBudgetEvery    = 5 * time.Second
	tabBudgetCooldown = 10 * time.Second
	tabBudgetStale    = 30 * time.Second
	tabBudgetFn       = tabProcessBudget // tests replace it
)

// tabProcessBudget is the memory all tab processes may hold together:
// half of physical memory (a quarter on Android, where the system kills
// background apps), at least 1 GiB; 0 when physical memory is unknown.
func tabProcessBudget() int64 {
	phys := gctune.PhysicalMemory()
	if phys <= 0 {
		return 0
	}
	b := phys / 2
	if androidenv.Active() {
		b = phys / 4
	}
	return max(b, 1<<30)
}

type tabBudgetEntry struct {
	total  int64     // this window's tab processes
	oldest time.Time // lastActive of its oldest discardable tab (zero: none)
	at     time.Time
}

var tabBudget struct {
	mu          sync.Mutex
	wins        map[weak.Pointer[Browser]]tabBudgetEntry
	lastDiscard time.Time
	discards    int // (tests)
}

// tickTabBudget runs on the UI ticker (tickTabs).
func (b *Browser) tickTabBudget() {
	now := time.Now()
	if now.Sub(b.tx.lastBudget) < tabBudgetEvery {
		return
	}
	b.tx.lastBudget = now
	var total int64
	var oldest *tab
	ms := b.memSaverPrefs()
	for _, t := range b.tabs {
		rp, ok := t.page.(*remotePage)
		if !ok {
			continue
		}
		n, ok := rp.processMemory()
		if !ok {
			continue
		}
		total += n
		if t.x.checking || t.loading || now.Before(t.x.retryAfter) || !b.discardable(t, ms) {
			continue
		}
		if oldest == nil || t.x.lastActive.Before(oldest.x.lastActive) {
			oldest = t
		}
	}
	e := tabBudgetEntry{total: total, at: now}
	if oldest != nil {
		e.oldest = oldest.x.lastActive
	}
	tabBudget.mu.Lock()
	defer tabBudget.mu.Unlock()
	if tabBudget.wins == nil {
		tabBudget.wins = map[weak.Pointer[Browser]]tabBudgetEntry{}
	}
	tabBudget.wins[weak.Make(b)] = e
	var sum int64
	mine := oldest != nil
	for w, o := range tabBudget.wins {
		if w.Value() == nil || now.Sub(o.at) > tabBudgetStale {
			delete(tabBudget.wins, w)
			continue
		}
		sum += o.total
		if w != weak.Make(b) && !o.oldest.IsZero() && (oldest == nil || o.oldest.Before(e.oldest)) {
			mine = false // another window holds an older tab
		}
	}
	budget := tabBudgetFn()
	if budget <= 0 || sum <= budget || !mine || now.Sub(tabBudget.lastDiscard) < tabBudgetCooldown {
		return
	}
	tabBudget.lastDiscard = now
	tabBudget.discards++
	oldest.x.retryAfter = now.Add(discardCheckEvery)
	b.tryDiscard(oldest)
}
