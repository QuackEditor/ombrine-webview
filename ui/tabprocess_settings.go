package ui

import (
	"encoding/json"
	htmltemplate "html/template"
	"net/url"
	"strings"

	"browser/engine"
	"browser/internal/i18n"
	"browser/profile"
)

// The tab-process switch on about:settings (Privacy and security): the
// same as -tab-process or BROWSER_TAB_PROCESS=1, and the only way to
// turn tab processes on where the browser takes no flags (Android). It
// applies to tabs opened afterwards. Shown only in builds that have tab
// processes.

const tabProcPrefsKey = "tabProcesses"

type tabProcPrefs struct {
	On bool `json:"on"`
}

func parseTabProcPrefs(raw []byte) tabProcPrefs {
	var p tabProcPrefs
	if len(raw) == 0 || len(raw) > 1024 || json.Unmarshal(raw, &p) != nil {
		return tabProcPrefs{}
	}
	return p
}

// tabProcessPref reports whether the profile turned tab processes on.
func tabProcessPref(ps *profile.PrefStore) bool {
	return ps != nil && parseTabProcPrefs(ps.Extra(tabProcPrefsKey)).On
}

func init() {
	if !tabProcessBuild {
		return
	}
	engine.RegisterSettingsSection(engine.SettingsSection{ID: "tab-processes", Title: "Tab processes", TitleMsg: i18n.M("settings.section.tab_processes", "Tab processes"), Group: engine.SettingsGroupPrivacy, Order: 900, // i18n:ignore: English title (TitleMsg is shown)
		KeywordsMsg: i18n.M("settings.tab_processes.keywords", "sandbox isolation process security experimental"),
		Render:      renderTabProcSettings, Action: tabProcSettingsAction})
}

var tabProcSettingsTmpl = htmltemplate.Must(htmltemplate.New("tab-processes").Funcs(i18n.Funcs()).Parse(`<form action="about:settings" method="get" data-apply="change">{{.C.Hidden}}
<div class="opt"><span class="lab">{{T "settings.tab_processes.on" "Run each tab in its own sandboxed process"}}<div class="desc">{{T "settings.tab_processes.on_desc" "Experimental. A page then cannot reach your files, the network or other tabs directly. Applies to tabs opened from now on; private tabs stay as they are. Some features do not work in such tabs yet."}}</div><div class="desc">{{T "settings.tab_processes.off_risk" "Without it, a flaw in a page could reach your saved passwords, cookies, files and other tabs, and a crash in one page can close the whole browser."}}</div>{{if .S}}<div class="desc" role="status">{{.S}}</div>{{end}}</span><input type="checkbox" name="on" aria-label="{{T "settings.tab_processes.on" "Run each tab in its own sandboxed process"}}"{{if .P.On}} checked{{end}}></div>
</form>`))

func renderTabProcSettings(c *engine.SettingsContext) htmltemplate.HTML {
	if c.Prefs == nil {
		return ""
	}
	var sb strings.Builder
	p := parseTabProcPrefs(c.Prefs.Extra(tabProcPrefsKey))
	status := ""
	if remoteTabsEnabled(p.On) {
		status = tabSandboxStatus() // tabsandbox.go: reduced or no sandbox here
	}
	_ = tabProcSettingsTmpl.Execute(&sb, map[string]any{"C": c, "P": p, "S": status})
	return htmltemplate.HTML(sb.String())
}

func tabProcSettingsAction(c *engine.SettingsContext, f url.Values) string {
	if c.Prefs == nil {
		return ""
	}
	raw, err := json.Marshal(tabProcPrefs{On: f.Get("on") == "on"})
	if err == nil {
		err = c.Prefs.SetExtra(tabProcPrefsKey, raw)
	}
	if err != nil {
		return i18n.T("settings.tab_layout.save_failed", "Settings could not be saved: {err}", "err", err.Error())
	}
	return engine.SettingsSavedMessage()
}
