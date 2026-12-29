//go:build (linux && !android && !nogpu) || (windows && !nogpu) || (darwin && !ios && !nogpu)

package tabproc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"browser/gfx/text"
	"browser/platform/helper"
	"browser/platform/sandbox"
)

func TestMain(m *testing.M) {
	SetMain(echo)
	if helper.IsInvocation() {
		f, err := helper.ParseFlags(os.Args[2:])
		if err == nil && f.Test && strings.HasSuffix(f.Home, "no-main") {
			SetMain(nil)
		}
	}
	sandbox.RunIfChild()
	os.Exit(m.Run())
}

func echo(c *sandbox.Child) {
	s, shm := c.Stage2(), c.Shm
	if err := c.Ready(nil); err != nil {
		c.Fail(err)
	}
	b := make([]byte, 4096)
	for {
		n, err := c.Conn.ReadMsg(b)
		if err != nil {
			return
		}
		out := b[:n]
		switch string(out) {
		case "crash":
			os.Exit(7)
		case "stuck":
			select {}
		case "probe":
			out = nil
			for _, r := range s.Probes() {
				out = binary.LittleEndian.AppendUint32(out, r)
			}
		default:
			if path, ok := strings.CutPrefix(string(out), "profile "); ok {
				// The path comes in the message: Flags.Home is encoded
				// on Windows.
				_, err := os.ReadFile(path)
				switch {
				case err == nil:
					out = []byte("readable")
				case profileDenied(err):
					out = []byte("denied")
				default:
					out = []byte("error: " + err.Error())
				}
			} else if a, err := netip.ParseAddrPort(strings.TrimPrefix(string(out), "dial ")); err == nil {
				// A real TCP connection to a listener of the test: the
				// sandbox must refuse the socket (Linux) or the
				// connection (Windows: an AppContainer without network
				// capabilities).
				out = errnoMsg(dial(a))
			}
		case "work":
			done := make(chan bool)
			go func() { time.Sleep(time.Millisecond); done <- true }()
			<-done
			runtime.GC()
			loc, err := time.LoadLocation("Europe/Paris")
			db := text.NewFontDB()
			face := db.Match([]string{"sans-serif"}, 400, 0, 100)
			if face == nil {
				os.Exit(11)
			}
			fontRead := false
			stop := errors.New("stop")
			visited := 0
			for _, dir := range text.DefaultFontDirs() {
				filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
					visited++
					if visited > 4096 {
						return stop
					}
					if err != nil || d.IsDir() {
						return nil
					}
					if ext := strings.ToLower(filepath.Ext(path)); ext != ".ttf" && ext != ".otf" {
						return nil
					}
					f, err := os.Open(path)
					if err == nil {
						var b [4]byte
						n, _ := f.Read(b[:])
						f.Close()
						fontRead = n == 4
					}
					if fontRead {
						return stop
					}
					return nil
				})
				if fontRead {
					break
				}
			}
			if !fontRead {
				os.Exit(14)
			}
			// The scan must index the system's fonts, not only the
			// built-in Go faces (on macOS it resolves each directory,
			// which needs its parents' metadata).
			families := db.Families()
			if !slices.ContainsFunc(families, func(f string) bool { return f != "Go" && !strings.HasPrefix(f, "Go ") }) {
				os.Exit(12)
			}
			out = []byte(fmt.Sprintf("cpu=%d zone=%v err=%v dirs=%v", runtime.NumCPU(), loc, err, text.DefaultFontDirs()))
		case "shm":
			shm[0] = 42
			out = []byte("ok")
		}
		if err := c.Conn.WriteMsg(out); err != nil {
			return
		}
	}
}

// dial connects with a deadline: a sandbox may drop the connection
// silently (Windows), while a reachable listener of the test answers at
// once.
func dial(a netip.AddrPort) error {
	c, err := net.DialTimeout("tcp", a.String(), 2*time.Second)
	if err == nil {
		c.Close()
	} else if os.IsTimeout(err) {
		return errors.New("timeout")
	}
	return err
}

// errnoMsg: "errno N" for a system error, else the error text.
func errnoMsg(err error) []byte {
	var e syscall.Errno
	if errors.As(err, &e) {
		return []byte(fmt.Sprintf("errno %d", uint32(e)))
	}
	return []byte(fmt.Sprint(err))
}

func start(t *testing.T, level sandbox.Level) *Proc {
	t.Helper()
	if level == sandbox.Reduced && runtime.GOOS == "darwin" {
		t.Skip("macOS has one sandbox level")
	}
	if _, why := helper.Available(level == sandbox.Reduced); why != "" {
		t.Skip(why)
	}
	p, err := Spawn(SpawnOptions{Require: level, TestReduced: level == sandbox.Reduced, ShmSize: 4096, Test: &helper.TestOptions{Home: probeHome(t), BrowserPID: os.Getpid()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func exchange(t *testing.T, p *Proc, msg string) []byte {
	t.Helper()
	timer := time.AfterFunc(20*time.Second, func() { p.Conn.Close() }) // the Windows probes and font scans are slow
	defer timer.Stop()
	if err := p.Conn.WriteMsg([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4096)
	n, err := p.Conn.ReadMsg(b)
	if err != nil {
		t.Fatal(err)
	}
	return b[:n]
}

func TestRole(t *testing.T) {
	for _, level := range []sandbox.Level{sandbox.Full, sandbox.Reduced} {
		t.Run(level.String(), func(t *testing.T) {
			p := start(t, level)
			if st := p.Strength(); st.Level != level || st.Detail == "" {
				t.Fatalf("strength %+v for %v", st, level)
			}
			if string(exchange(t, p, "hello")) != "hello" {
				t.Fatal("echo")
			}
			exchange(t, p, "shm")
			if p.Shm[0] != 42 {
				t.Fatal("mapping")
			}
			b := exchange(t, p, "probe")
			var res []uint32
			for i := 0; i+4 <= len(b); i += 4 {
				res = append(res, binary.LittleEndian.Uint32(b[i:]))
			}
			if bad := checkProbes(res, level == sandbox.Reduced); len(bad) > 0 {
				t.Fatal(bad)
			}
			if got := string(exchange(t, p, "profile "+secretFile(t))); got != "denied" {
				t.Fatalf("profile: %s", got)
			}
			for _, network := range []string{"tcp4", "tcp6"} {
				l, err := net.Listen(network, map[string]string{"tcp4": "127.0.0.1:0", "tcp6": "[::1]:0"}[network])
				if err != nil {
					t.Logf("%s: no listener: %v", network, err)
					continue
				}
				got := string(exchange(t, p, "dial "+l.Addr().String()))
				l.Close()
				if !slices.Contains(socketDenied, got) && !(level == sandbox.Reduced && reducedHasNetwork) {
					t.Fatalf("%s connection to %v: %s", network, l.Addr(), got)
				}
			}
			t.Log(string(exchange(t, p, "work")))
		})
	}
}

func TestDeath(t *testing.T) {
	for _, msg := range []string{"crash", "stuck"} {
		t.Run(msg, func(t *testing.T) {
			p := start(t, sandbox.Full)
			p.Conn.WriteMsg([]byte(msg))
			if msg == "stuck" {
				p.Kill()
			}
			select {
			case <-p.Done():
				if p.ExitState() == nil || p.ExitState().Success() {
					t.Fatal("exit state")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("not reaped")
			}
		})
	}
}

func TestOptions(t *testing.T) {
	for _, o := range []SpawnOptions{{ShmSize: -1}, {ShmSize: 1}, {ShmSize: helper.MaxShm + 4096}, {Caps: sandbox.VideoDecode}, {Caps: 0x80}} {
		if p, err := Spawn(o); err == nil {
			p.Close()
			t.Fatalf("accepted invalid options %+v", o)
		}
	}
}

func TestMissingMain(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	p, err := Spawn(SpawnOptions{ShmSize: 4096, Test: &helper.TestOptions{Home: "/no-main"}})
	if err == nil {
		p.Close()
		t.Fatal("missing main accepted")
	}
}

func TestProfile(t *testing.T) {
	if _, why := helper.Available(false); why != "" {
		t.Skip(why)
	}
	home := t.TempDir()
	p, err := Spawn(SpawnOptions{ShmSize: 4096, Test: &helper.TestOptions{Home: home}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if got := string(exchange(t, p, "profile "+secretFile(t))); got != "denied" {
		t.Fatalf("profile: %s", got)
	}
}

// secretFile is a file in a profile directory only the user may read.
func secretFile(t *testing.T) string {
	dir := filepath.Join(t.TempDir(), "profile")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "secret")
	if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
