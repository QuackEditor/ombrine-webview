//go:build linux

package tabproc

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"browser/platform/helper"
	"browser/platform/sandbox"
)

// socketDenied: the errors of a connection attempt from a tab process;
// seccomp refuses socket() with EACCES, in both sandbox levels.
var socketDenied = []string{"errno 13"}

const reducedHasNetwork = false

// profileDenied: the profile is outside the tab's mount namespace
// (missing) or refused by Landlock.
func profileDenied(err error) bool { return os.IsNotExist(err) || os.IsPermission(err) }

// probeHome: the escape probes try the user's home directory.
func probeHome(t *testing.T) string { return os.Getenv("HOME") }

func checkProbes(res []uint32, reduced bool) []string { return tabProbes(res) }

// tabProbes: the tab role (no GPU) also may not make memory executable;
// the shared probe table accepts those probes skipped (GPU roles).
func tabProbes(res []uint32) []string {
	bad := helper.CheckProbes(res)
	for i, p := range helper.Probes {
		if (p.Name == helper.ProbeExecMmap || p.Name == helper.ProbeExecMprotect) && (i >= len(res) || res[i] != helper.EPERM) {
			r := uint32(helper.ProbeSkipped)
			if i < len(res) {
				r = res[i]
			}
			bad = append(bad, fmt.Sprintf("%s: %#x, want EPERM", p.Name, r))
		}
	}
	return bad
}

func TestBadDescriptors(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	flags := helper.Flags{Role: Role, Stage: 1, Shm: 4096}
	p, err := os.StartProcess("/proc/self/exe", append([]string{"test", helper.Marker}, flags.Args()...), &os.ProcAttr{Env: []string{}, Files: []*os.File{f, f, f, f, f}})
	if err != nil {
		t.Fatal(err)
	}
	st, err := p.Wait()
	if err != nil || st.ExitCode() != 2 {
		t.Fatal(st, err)
	}
}

func TestForbidden(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	// Spawn hides how a failed start ended, so go through platform/helper:
	// only death by SIGSYS proves seccomp stopped the call (an exec that
	// succeeded, or a ptrace that failed with an errno, would end the
	// start-up too).
	for _, call := range []string{"exec", "ptrace"} {
		t.Run(call, func(t *testing.T) {
			p, err := helper.Spawn(helper.SpawnOptions{Role: Role, Mode: helper.ModeFull, ShmSize: 4096, Test: &helper.TestOptions{Forbid: call}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				p.Kill()
				<-p.Done()
				p.Conn.Close()
				p.Unmap()
			}()
			p.WaitReady(10*time.Second, nil)
			select {
			case <-p.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("tab process survived the forbidden call")
			}
			ws, ok := p.ExitState().Sys().(syscall.WaitStatus)
			if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGSYS {
				t.Errorf("%s: exit %v, want SIGSYS", call, p.ExitState())
			}
		})
	}
}

// The Android sandbox (seccomp only), forced on a desktop: the escape
// probes hold, the user's files and the network stay out of reach, and
// no Landlock or namespace is claimed.
func TestRoleSeccompOnly(t *testing.T) {
	if _, why := helper.Available(true); why != "" {
		t.Skip(why)
	}
	p, err := Spawn(SpawnOptions{Require: sandbox.Reduced, TestSeccompOnly: true, ShmSize: 4096,
		Test: &helper.TestOptions{Home: probeHome(t), BrowserPID: os.Getpid()}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	st := p.Strength()
	if st.Level != sandbox.Reduced || !strings.Contains(st.Detail, "nnp") || !strings.Contains(st.Detail, "seccomp") || strings.Contains(st.Detail, "landlock") || strings.Contains(st.Detail, "userns") {
		t.Fatalf("strength %+v", st)
	}
	b := exchange(t, p, "probe")
	var res []uint32
	for i := 0; i+4 <= len(b); i += 4 {
		res = append(res, binary.LittleEndian.Uint32(b[i:]))
	}
	if bad := tabProbes(res); len(bad) > 0 {
		t.Fatal(bad)
	}
	// Files of the same user (the Android app's profile) cannot be
	// opened, nor looked up.
	if got := string(exchange(t, p, "profile "+secretFile(t))); got != "denied" {
		t.Fatalf("profile: %s", got)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got := string(exchange(t, p, "dial "+l.Addr().String())); !slices.Contains(socketDenied, got) {
		t.Fatalf("connection: %s", got)
	}
}
