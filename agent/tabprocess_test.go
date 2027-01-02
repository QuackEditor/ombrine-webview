package agent

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"browser/mcp"
	"browser/profile"
)

// tabProcessHost is a browser whose tabs run in sandboxed tab
// processes: the agent gets no in-process page for them (Tab.Page nil).
type tabProcessHost struct{ Host }

func (h tabProcessHost) Tabs() []Tab {
	ts := h.Host.Tabs()
	for i := range ts {
		ts[i].Page = nil
	}
	return ts
}

func (h tabProcessHost) NewTab(ctx context.Context, u string) (Tab, error) {
	t, err := h.Host.NewTab(ctx, u)
	t.Page = nil
	return t, err
}

// Page tools refuse a tab-process tab with an explanation, never run
// without the page (or its guard) and never panic.
func TestAgentRefusesTabProcessTabs(t *testing.T) {
	if testing.Short() {
		t.Skip("browser test")
	}
	prof := profile.OpenInMemory()
	defer prof.Close()
	base := NewHeadless(HeadlessConfig{Profile: prof, Width: 400, Height: 300})
	defer base.Close()
	ctl := NewController(ControllerConfig{Host: tabProcessHost{base}, Mode: Isolated})
	sess := ctl.NewSession("http", "agent", Scopes{ScopeInspect: true, ScopeInteract: true})
	defer sess.Close()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = ctl.Server().ServeStdio(ctx, sr, sw, sess); sw.Close() }()
	c := mcp.NewStdioClient(cr, cw, mcp.Implementation{Name: "test", Version: "1"})
	defer func() { c.Close(); cw.Close() }()
	call := func(name string, args map[string]any) string {
		cctx, ccancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer ccancel()
		res, err := c.CallTool(cctx, name, args, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res.Text()
	}
	if got := call("browser_tabs", map[string]any{"action": "new"}); !strings.Contains(got, "sandboxed tab process") {
		t.Fatalf("new tab: %s", got)
	}
	for _, tool := range []string{"browser_snapshot", "browser_navigate"} {
		args := map[string]any{}
		if tool == "browser_navigate" {
			args["url"] = "about:blank"
		}
		if got := call(tool, args); !strings.Contains(got, "sandboxed tab process") {
			t.Fatalf("%s: %s", tool, got)
		}
	}
}
