package engine

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"browser/internal/widgetid"
	"browser/profile"
	"browser/profile/widgets"
)

func TestAppLibrary(t *testing.T) {
	dir := t.TempDir()
	prof := profile.OpenInMemoryWithPrefs(profile.Prefs{DownloadDir: dir}, nil)
	t.Cleanup(func() { prof.Close() })
	store, _ := prof.Widgets()
	installTestWidget(t, store)
	id := store.List()[0].ID
	if err := prof.LocalStorage(id.Origin()).Set("secret", "user score"); err != nil {
		t.Fatal(err)
	}
	opened := make(chan widgetid.ID, 3)
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof; c.OpenAppEditor = func(id widgetid.ID) { opened <- id } })
	tp.load("about:apps?do=edit&id=" + string(id))
	if len(opened) != 0 {
		t.Fatal("navigation triggered edit")
	}
	act := func(action string) { ipAct(tp, formWith("do", action), nil, "do="+action) }
	act("create")
	act("edit")
	if len(opened) != 2 || <-opened != "" || <-opened != id {
		t.Fatal("wrong editor target")
	}
	act("favorite")
	if w, _ := store.Get(id); !w.Favorite {
		t.Fatal("favorite not persisted")
	}
	act("duplicate")
	list := store.List()
	if len(list) != 2 || list[1].Name != "Copy of Example" || list[1].Favorite {
		t.Fatal(list)
	}
	if v, _ := prof.LocalStorage(list[1].ID.Origin()).Get("secret"); v != "" {
		t.Fatal("copied user data")
	}
	tp.load("about:apps?view=favorites")
	if strings.Contains(docText(tp), "Copy of Example") || !hasElement(tp, named("button", "do", "unfavorite")) {
		t.Fatal("favorites", docText(tp))
	}
	act("export")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(err, files)
	}
	archive, err := zip.OpenReader(dir + string(os.PathSeparator) + files[0].Name())
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 2 {
		t.Fatal("unexpected archive contents")
	}
	for _, f := range archive.File {
		if f.Name != "index.html" && f.Name != "widget.json" {
			t.Fatal(f.Name)
		}
	}
	if err = store.MarkOpened(id); err != nil {
		t.Fatal(err)
	}
	tp.load("about:apps?view=recent")
	if !strings.Contains(docText(tp), "Example") || strings.Contains(docText(tp), "Copy of Example") {
		t.Fatal(docText(tp))
	}
	tp.load("about:apps?q=cOpY")
	if hasElement(tp, named("button", "do", "unfavorite")) || !strings.Contains(docText(tp), "Copy of Example") {
		t.Fatal(docText(tp))
	}
}

func TestAppLibraryPrivate(t *testing.T) {
	p := profile.OpenPrivate(profile.Prefs{}, nil)
	defer p.Close()
	s, _ := p.Widgets()
	installTestWidget(t, s)
	id := s.List()[0].ID
	tp := newTestPage(t, false, func(c *Config) { c.Profile = p; c.OpenAppEditor = func(widgetid.ID) { t.Error("private edit") } })
	for _, action := range []string{"create", "edit", "favorite", "duplicate", "delete"} {
		html := tp.Page.widgetsPage(url.Values{"do": {action}, "id": {string(id)}}, &ipCtx{Action: true})
		if strings.Contains(html, `value="create"`) || strings.Contains(html, `value="favorite"`) {
			t.Fatal("private write actions")
		}
	}
	if list := s.List(); len(list) != 1 || list[0].Favorite {
		t.Fatal(list)
	}
}

func TestLibraryPackageActions(t *testing.T) {
	dir := t.TempDir()
	prof := profile.OpenInMemoryWithPrefs(profile.Prefs{DownloadDir: dir}, nil)
	t.Cleanup(func() { prof.Close() })
	s, _ := prof.Widgets()
	installTestWidget(t, s)
	id := s.List()[0].ID
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof })
	tp.load("about:apps")
	icon := filepath.Join(dir, "icon.png")
	f, err := os.Create(icon)
	if err != nil {
		t.Fatal(err)
	}
	pic := image.NewRGBA(image.Rect(0, 0, 60, 40))
	for i := range pic.Pix {
		pic.Pix[i] = 255
	}
	if err = png.Encode(f, pic); err != nil {
		t.Fatal(err)
	}
	f.Close()
	act := func(action, path string) {
		t.Helper()
		ipAct(tp, formWith("do", action), map[string]string{"path": path}, "do="+action)
	}
	act("icon", icon)
	if w, _ := s.Get(id); len(w.Icon) != widgets.IconBytes || w.Icon[0] != 255 {
		t.Fatal("missing icon")
	}
	act("package", "")
	files, _ := filepath.Glob(filepath.Join(dir, "*.ombrine"))
	if len(files) != 1 {
		t.Fatal(files, docText(tp))
	}
	path := files[0]
	act("reset-icon", "")
	if w, _ := s.Get(id); w.Icon != nil {
		t.Fatal("reset failed")
	}
	act("review", path)
	if len(s.List()) != 1 || !strings.Contains(docText(tp), "unverified") {
		t.Fatal("expected confirmation", docText(tp))
	}
	var changed bytes.Buffer
	if err = s.WritePackage(id, &changed); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, changed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ipAct(tp, formWith("do", "install"), nil, "do=install")
	if len(s.List()) != 1 || !strings.Contains(docText(tp), "package changed") {
		t.Fatal("changed package", docText(tp))
	}
	act("review", path)
	ipAct(tp, formWith("do", "install"), nil, "do=install")
	list := s.List()
	if len(list) != 2 || list[1].Source != widgets.Imported || list[1].ID == id || list[1].Kind != widgets.Offline {
		t.Fatal(list)
	}
}

func TestLibraryPicker(t *testing.T) {
	prof := profile.OpenInMemory()
	t.Cleanup(func() { prof.Close() })
	s, _ := prof.Widgets()
	installTestWidget(t, s)
	id := s.List()[0].ID
	var buf bytes.Buffer
	if err := s.WritePackage(id, &buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Test.ombrine")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	icon := path + ".png"
	buf.Reset()
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(icon, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	type request struct {
		icon  bool
		reply func(string)
	}
	requests := make(chan request, 1)
	tp := newTestPage(t, false, func(c *Config) {
		c.Profile = prof
		c.PickAppFile = func(icon bool, reply func(string)) { requests <- request{icon, reply} }
	})
	tp.load("about:apps")
	pick := func(action string) func(string) {
		t.Helper()
		ipAct(tp, formWith("do", action), nil, "do="+action)
		select {
		case req := <-requests:
			if req.icon != (action == "pick-icon") {
				t.Fatal(action)
			}
			return req.reply
		default:
			t.Fatalf("no request for %s", action)
			return nil
		}
	}
	pick("pick-package")("")
	tp.idle()
	if strings.Contains(docText(tp), "unverified") {
		t.Fatal("cancel opened review")
	}
	pick("pick-package")(path)
	tp.waitFor("review", func(d *Doc) bool { return findForm(d, formWith("do", "install")) != nil })
	if len(s.List()) != 1 {
		t.Fatal("picker installed package")
	}
	late := pick("pick-icon")
	tp.load("about:blank")
	late(icon)
	tp.idle()
	if w, _ := s.Get(id); len(w.Icon) != 0 {
		t.Fatal("late reply changed icon")
	}
	tp.load("about:apps")
	pick("pick-icon")(icon)
	tp.waitFor("icon", func(d *Doc) bool { w, _ := s.Get(id); return len(w.Icon) == widgets.IconBytes })
}

func TestLibraryUpdateAndRollback(t *testing.T) {
	prof := profile.OpenInMemory()
	t.Cleanup(func() { prof.Close() })
	s, _ := prof.Widgets()
	installTestWidget(t, s)
	id := s.List()[0].ID
	path := filepath.Join(t.TempDir(), "app.ombrine")
	export := func() {
		t.Helper()
		var b bytes.Buffer
		if err := s.WritePackage(id, &b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tp := newTestPage(t, false, func(c *Config) { c.Profile = prof })
	tp.load("about:apps")
	act := func(action string) {
		t.Helper()
		ipAct(tp, formWith("do", action), map[string]string{"path": path}, "do="+action)
	}
	export()
	act("review")
	act("install")
	if len(s.List()) != 2 {
		t.Fatal(docText(tp))
	}
	installed := s.List()[1]
	origin := installed.ID.Origin()
	if err := prof.LocalStorage(origin).Set("save", "level 12"); err != nil {
		t.Fatal(err)
	}
	publish := func(body string) {
		t.Helper()
		if _, err := s.Apply(id, widgets.Change{Write: map[string][]byte{"index.html": []byte(body)}}); err != nil {
			t.Fatal(err)
		}
		export()
	}
	publish("release two")
	act("review")
	if !strings.Contains(docText(tp), "Install separate copy") {
		t.Fatal(docText(tp))
	}
	publish("release three")
	act("update-package")
	if !strings.Contains(docText(tp), "package changed") {
		t.Fatal(docText(tp))
	}
	act("review")
	act("update-package")
	check := func(release int, want string) {
		t.Helper()
		info, ok := s.InstalledRelease(installed.ID)
		code, err := s.ReadFile(installed.ID, "index.html")
		score, _ := prof.LocalStorage(origin).Get("save")
		if !ok || len(s.List()) != 2 || info.Release != release || err != nil || string(code) != want || score != "level 12" {
			t.Fatal(info, err, string(code), score, docText(tp))
		}
	}
	check(3, "release three")
	ipAct(tp, allOf(formWith("do", "versions"), formWith("id", string(installed.ID))), nil, "do=versions")
	if !strings.Contains(docText(tp), "Release 1") {
		t.Fatal(docText(tp))
	}
	act("restore")
	check(1, "<title>Example</title>")
	ipAct(tp, allOf(formWith("do", "undo"), formWith("id", string(installed.ID))), nil, "do=undo")
	check(3, "release three")
}

func TestLibraryDiscoverViews(t *testing.T) {
	for _, private := range []bool{false, true} {
		var prof *profile.Profile
		if private {
			prof = profile.OpenPrivate(profile.Prefs{}, nil)
		} else {
			prof = profile.OpenInMemory()
		}
		t.Cleanup(func() { prof.Close() })
		tp := newTestPage(t, false, func(c *Config) { c.Profile = prof })
		for _, view := range []string{"discover", "updates"} {
			tp.load("about:apps?view=" + view + "&do=install&digest=invalid")
			text := docText(tp)
			if private && (strings.Contains(text, "Discover") || strings.Contains(text, "catalogue")) {
				t.Fatal(text)
			}
			if !private && (!strings.Contains(text, "No catalogue is configured") || !strings.Contains(text, "My apps")) {
				t.Fatal(text)
			}
			if hasElement(tp, named("button", "do", "install")) || hasElement(tp, named("button", "do", "catalog-refresh")) {
				t.Fatal("unexpected action")
			}
		}
	}
}

func TestLibraryCategoryLinks(t *testing.T) {
	d := wgPage{Category: "games", View: "discover", Query: "a & b", categoryCounts: map[string]int{}, Writable: true, Catalog: true, Configured: true, Ready: true, Bundled: true}
	if d.includeCategory("creative") || !d.includeCategory("games") || d.includeCategory("") {
		t.Fatal("wrong category match")
	}
	if d.categoryCounts[""] != 3 || d.categoryCounts["other"] != 1 {
		t.Fatal(d.categoryCounts)
	}
	u, err := url.Parse(string(d.ViewURL("creative")))
	if err != nil || u.Query().Get("q") != d.Query || u.Query().Get("view") != "discover" || u.Query().Get("category") != "creative" {
		t.Fatal(u, err)
	}
	d.Cards = []catalogCard{{Letter: "A"}}
	page := renderWidgets(d)
	if !strings.Contains(page, `value="catalog-launch"`) || !strings.Contains(page, `name="category" value="games"`) {
		t.Fatal("missing launch or search filter")
	}
	d.Bundled = false
	page = renderWidgets(d)
	if strings.Contains(page, `value="catalog-launch"`) || !strings.Contains(page, `value="catalog-review"`) {
		t.Fatal("ordinary catalogue must still review")
	}
}

func TestDiscoverOnlinePermissions(t *testing.T) {
	var card catalogCard
	card.Name = "Rates"
	card.Kind = string(widgets.Online)
	card.Servers = []string{"https://one.example", "https://two.example"}
	for _, bundled := range []bool{false, true} {
		page := renderWidgets(wgPage{View: "discover", Writable: true, Catalog: true, Configured: true, Ready: true, Bundled: bundled, Cards: []catalogCard{card}})
		if !strings.Contains(page, "Online: 2 servers") || !strings.Contains(page, `value="catalog-review"`) || strings.Contains(page, `value="catalog-launch"`) {
			t.Fatalf("missing online badge or review for bundled=%v", bundled)
		}
	}
}

func TestAppLibraryMyAppsLink(t *testing.T) {
	// In a bundled browser the bare URL opens Discover, including after
	// launching a card. My apps and clearing a category must opt out.
	d := wgPage{Writable: true, Catalog: true, Bundled: true, View: "discover"}
	if !strings.Contains(renderWidgets(d), `href="about:apps?view=mine"`) {
		t.Fatal("missing explicit My apps link")
	}
	d = wgPage{Writable: true, Category: "games"}
	if got := d.ViewURL(""); got != "about:apps?view=mine" {
		t.Fatalf("clearing a local category switched views: %q", got)
	}
}
