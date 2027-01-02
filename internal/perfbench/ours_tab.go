//go:build linux

package perfbench

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"browser/netload"
	"browser/platform"
	bprofile "browser/profile"
	"browser/tabproc/host"
	"browser/tabproc/proto"
)

// Tab mode (Config.Tab, perfbench -tab): "ours" runs the scenario in a
// sandboxed tab process (tabproc/host), as the browser with tab
// processes on, instead of an engine.Page in the child. The child is the
// browser side: it keeps the network (the counting transport to the
// replay server), sends input and reads frames; the tab process runs the
// page. Scripts run through host.Tab.BenchEval, which only a tab started
// with host.Options.Bench answers (the browser never sets it).
//
// Results keep the "ours" label, so a tab-mode run compares with an
// in-process run through -baseline. Differences from the in-process
// driver: no per-phase tracer or profiles of the page (they happen in
// the tab process), and peak and settled memory add the tab process to
// the child. Main-thread CPU is the tab's page-loop thread, as in one
// process (the tab reports its thread: KBenchLoop).

// tabDriver drives a page in a tab process (Driver).
type tabDriver struct {
	t   *host.Tab
	net *countingTransport

	loopTID    int // host thread ID of the tab's page loop (0: unknown)
	loads      atomic.Int32
	loading    atomic.Bool
	navStart   atomic.Int64
	firstFrame atomic.Int64
	url        atomic.Value
}

func (td *tabDriver) Navigate(ctx context.Context, url string) error {
	td.navStart.CompareAndSwap(0, time.Now().UnixNano())
	return td.t.Navigate(url)
}

func (td *tabDriver) Eval(ctx context.Context, expr string) (json.RawMessage, error) {
	ctx, cancel := boundCtx(ctx)
	defer cancel()
	v, err := td.t.BenchEval(ctx, expr)
	if err != nil && ctx.Err() != nil {
		u, _ := td.url.Load().(string)
		return nil, fmt.Errorf("evaluation timed out (page at %s)", trunc(u, 160))
	}
	return v, err
}

func (td *tabDriver) Mouse(ctx context.Context, kind string, x, y float64) error {
	ev := platform.MouseEvent{X: px(x), Y: px(y), Kind: platform.MouseMove}
	switch kind {
	case "down":
		ev.Kind, ev.Buttons = platform.MouseDown, 1
	case "up":
		ev.Kind = platform.MouseUp
	}
	return td.t.SendInput(ev)
}

func (td *tabDriver) Wheel(ctx context.Context, x, y, dx, dy float64) error {
	return td.t.SendInput(platform.WheelEvent{X: px(x), Y: px(y), DX: dx, DY: dy, DeltaMode: platform.DeltaPixel})
}

func (td *tabDriver) Key(ctx context.Context, k KeySpec) error {
	if err := td.t.SendInput(platform.KeyEvent{Key: k.Key, Code: k.Code, Text: k.Text, Down: true}); err != nil {
		return err
	}
	return td.t.SendInput(platform.KeyEvent{Key: k.Key, Code: k.Code, Down: false})
}

// tabCPU is the tab process's CPU time.
func (td *tabDriver) tabCPU() time.Duration {
	d, _ := procCPU(td.t.Pid())
	return d
}

// loopCPU is the tab's page-loop thread's CPU time, as the in-process
// driver's main CPU (the whole tab process if the thread is unknown).
func (td *tabDriver) loopCPU() time.Duration {
	if td.loopTID > 0 {
		if d, ok := threadCPU(td.t.Pid(), td.loopTID); ok {
			return d
		}
	}
	return td.tabCPU()
}

// findLoopThread maps the tab's page-loop thread (its ID in the tab's PID
// namespace, host.Tab.BenchLoopThread) to a host thread of the tab
// process through the NSpid lines of /proc/PID/task/*/status.
func (td *tabDriver) findLoopThread(ctx context.Context) {
	// 0 until the page loop has run its first step: ask again
	var ns int
	for {
		var err error
		ns, err = td.t.BenchLoopThread(ctx)
		if err != nil {
			return
		}
		if ns > 0 {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	pid := td.t.Pid()
	dir := fmt.Sprintf("/proc/%d/task", pid)
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		b, err := os.ReadFile(dir + "/" + e.Name() + "/status")
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			rest, ok := strings.CutPrefix(line, "NSpid:")
			if !ok {
				continue
			}
			f := strings.Fields(rest)
			if len(f) > 0 && f[len(f)-1] == strconv.Itoa(ns) {
				td.loopTID, _ = strconv.Atoi(f[0])
				return
			}
		}
	}
}

func (td *tabDriver) Sample(ctx context.Context) Sample {
	n, last := td.net.state()
	return Sample{Busy: td.loopCPU(), Inflight: n, LastNet: last, Loads: int(td.loads.Load())}
}

func (td *tabDriver) CPU() (time.Duration, time.Duration) {
	return td.loopCPU(), td.tabCPU() + selfCPU()
}

func (td *tabDriver) StepBoundary(ctx context.Context, i int, name string) {}

// tabRun runs cfg's scenario in a tab process (childRun's tab mode).
func tabRun(cfg childConfig, res *RunResult, loader *netload.Loader, ct *countingTransport, ua string) {
	res.Tab = true
	td := &tabDriver{net: ct}
	t, err := host.Start(host.Options{
		Loader: loader, W: cfg.Opts.Width, H: cfg.Opts.Height, DPR: 1,
		Scripting: true, UserAgent: ua, Bench: true, Stderr: os.Stderr,
		// web storage, as the browser gives every tab (in one process the
		// page keeps it in memory): without it localStorage throws and
		// pages take other paths (amazon.fr shows no cookie banner)
		Profile: bprofile.OpenInMemory(),
		OnFrame: func(*image.RGBA, image.Rectangle) {
			if td.navStart.Load() != 0 && td.firstFrame.Load() == 0 {
				td.firstFrame.Store(time.Now().UnixNano())
			}
		},
		OnState: func(s proto.State) {
			td.url.Store(s.URL)
			if td.loading.Swap(s.Loading) && !s.Loading {
				td.loads.Add(1)
			}
		},
		OnDialog: func(d proto.Dialog, _ <-chan struct{}) proto.DialogResult {
			return proto.DialogResult{OK: true, Value: d.Default}
		},
	})
	if err != nil {
		res.Error = "tab process: " + err.Error()
		return
	}
	defer t.Close()
	td.t = t
	res.Sandbox = t.Strength().Detail
	lctx, lcancel := context.WithTimeout(context.Background(), 10*time.Second)
	td.findLoopThread(lctx)
	lcancel()
	if td.loopTID == 0 {
		fmt.Fprintln(os.Stderr, "perfbench: tab page loop thread not found; main CPU is the whole tab process")
	}
	t.SendInput(platform.FocusEvent{Focused: true})
	o := cfg.Opts
	total := time.Duration(len(cfg.Scenario.Steps)+2) * (o.Cap + 30*time.Second)
	for _, st := range cfg.Scenario.Steps {
		total += st.Timeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), total)
	defer cancel()
	runScenario(ctx, td, cfg.Scenario, o, res)
	if ff, ns := td.firstFrame.Load(), td.navStart.Load(); ff != 0 && ns != 0 {
		res.FirstFrame = ms(time.Duration(ff - ns))
	}
	ct.mu.Lock()
	res.Expired = append([]string(nil), ct.expired...)
	ct.mu.Unlock()
	pid := t.Pid()
	res.TabPeakRSSKB = statusKB(pid, "status", "VmHWM")
	res.PeakRSSKB = statusKB(0, "status", "VmHWM") + res.TabPeakRSSKB
	res.MaxSTWms = maxSTW()
	time.Sleep(settleWait)
	res.SettledRSSKB = statusKB(0, "status", "VmRSS") + statusKB(pid, "status", "VmRSS")
}
