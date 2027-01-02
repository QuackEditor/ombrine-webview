package ui

import (
	"context"
	"image"
	"strings"

	"browser/engine"
	"browser/internal/i18n"
	"browser/internal/widgetid"
	"browser/netload"
	"browser/platform"
	"browser/profile"
	"browser/tabproc/host"
)

func (b *Browser) widgetBadge(t *tab, addr string) string {
	if !strings.HasPrefix(addr, "app:") {
		return ""
	}
	id := pageWidget(addr)
	if id == "" {
		return ""
	}
	l := b.tabLoader(t)
	if l == nil || l.Widgets == nil {
		return ""
	}
	info, ok := l.Widgets(id.Origin())
	if !ok {
		return ""
	}
	if !info.Online {
		return i18n.T("internalpages_widgets.badge_offline", "Offline")
	}
	return i18n.T("internalpages_widgets.badge_online", "Online: {n, plural, one {# server} other {# servers}}", "n", len(info.Servers))
}

// Across all windows. A tile never borrows a web tab or falls back to
// running its scripts in the browser. Its Open link remains available.
var widgetSlots = make(chan struct{}, 8)

func widgetTileRunner(prof *profile.Profile, l *netload.Loader) engine.WidgetTileRunner {
	return func(ctx context.Context, id widgetid.ID, w, h int, in <-chan platform.Event, frame func(*image.RGBA)) {
		select {
		case widgetSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-widgetSlots }()
		if ctx.Err() != nil {
			return
		}
		tab, err := host.Start(host.Options{Widget: id, WidgetProfile: prof, Loader: l, W: w, H: h, Shm: 4 << 20, Scripting: true, Require: tabSandboxLevel(), ExactLevel: true, OnFrame: func(img *image.RGBA, _ image.Rectangle) { frame(img) }})
		if err != nil {
			return
		}
		defer tab.Close()
		defer func() {
			select {
			case <-tab.WidgetInvalidated():
				frame(nil)
			default:
			}
		}()
		if ctx.Err() != nil || tab.Navigate(id.Origin()+"/") != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-tab.Done():
				return
			case ev := <-in:
				if err := tab.SendInput(ev); err != nil {
					return
				}
			}
		}
	}
}
