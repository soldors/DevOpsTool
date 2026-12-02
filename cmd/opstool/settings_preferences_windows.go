package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"opstool/internal/core"
	"opstool/internal/core/atomicfile"
)

type appPreferences struct {
	Theme            string `json:"theme"`
	Accent           string `json:"accent"`
	Scale            int32  `json:"scale"`
	Density          string `json:"density"`
	EditorFont       string `json:"editorFont"`
	EditorSize       int32  `json:"editorSize"`
	EditorAutoIndent bool   `json:"editorAutoIndent"`
	EditorWrap       bool   `json:"editorWrap"`
	QueryRows        int    `json:"queryRows"`
	QueryTimeout     int    `json:"queryTimeout"`
	ExplorerPage     int    `json:"explorerPage"`
	SSHFont          string `json:"sshFont"`
	SSHSize          int32  `json:"sshSize"`
	SSHBackground    string `json:"sshBackground"`
	SSHHighlight     bool   `json:"sshHighlight"`
	SSHDownloadDir   string `json:"sshDownloadDir"`
	ConfirmOnExit    bool   `json:"confirmOnExit"`
}

var preferenceFonts = []string{"Consolas", "Cascadia Mono", "Courier New"}
var queryTimeoutChoices = []int{15, 30, 60, 120, 300, 900}
var queryRowChoices = []int{100, 500, 1000, 5000, core.PreviewRowLimit}
var explorerPageChoices = []int{50, 100, 200, 500, -1}
var settingsFontSizes = []int32{11, 13, 15, 17, 19}
var settingsScales = []int32{90, 100, 110, 125}

func defaultAppPreferences() appPreferences {
	return appPreferences{
		Theme: "light", Accent: "indigo", Scale: 100, Density: "normal",
		EditorFont: "Consolas", EditorSize: 13, EditorAutoIndent: true,
		QueryRows: core.PreviewRowLimit, QueryTimeout: int(core.DefaultQueryTimeout.Seconds()), ExplorerPage: explorerPageSize,
		SSHFont: "Consolas", SSHSize: 13, SSHBackground: "follow",
	}
}

func supportedPreference[T comparable](value, fallback T, allowed ...T) T {
	for _, option := range allowed {
		if value == option {
			return value
		}
	}
	return fallback
}

func (p appPreferences) normalized() appPreferences {
	def := defaultAppPreferences()
	p.Theme = supportedPreference(p.Theme, def.Theme, "light", "dark")
	p.Accent = supportedPreference(p.Accent, def.Accent, "indigo", "blue", "teal")
	p.Scale = supportedPreference(p.Scale, def.Scale, settingsScales...)
	p.Density = supportedPreference(p.Density, def.Density, "compact", "normal", "spacious")
	p.EditorFont = supportedPreference(p.EditorFont, def.EditorFont, preferenceFonts...)
	p.EditorSize = supportedPreference(p.EditorSize, def.EditorSize, settingsFontSizes...)
	p.QueryRows = supportedPreference(p.QueryRows, def.QueryRows, queryRowChoices...)
	p.QueryTimeout = supportedPreference(p.QueryTimeout, def.QueryTimeout, queryTimeoutChoices...)
	p.ExplorerPage = supportedPreference(p.ExplorerPage, def.ExplorerPage, explorerPageChoices...)
	p.SSHFont = supportedPreference(p.SSHFont, def.SSHFont, preferenceFonts...)
	p.SSHSize = supportedPreference(p.SSHSize, def.SSHSize, settingsFontSizes...)
	p.SSHBackground = supportedPreference(p.SSHBackground, def.SSHBackground, "follow", "light", "dark")
	if !filepath.IsAbs(p.SSHDownloadDir) {
		p.SSHDownloadDir = ""
	} else {
		p.SSHDownloadDir = filepath.Clean(p.SSHDownloadDir)
	}
	return p
}

func loadAppPreferences(path string) (appPreferences, error) {
	p := defaultAppPreferences()
	if path == "" {
		return p, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return defaultAppPreferences(), err
	}
	return p.normalized(), nil
}

func saveAppPreferences(path string, p appPreferences) error {
	if path == "" {
		return nil // verification windows keep changes in memory
	}
	raw, err := json.MarshalIndent(p.normalized(), "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return atomicfile.Replace(f.Name(), path)
}

func (d *nativeWindow) preferences() appPreferences {
	if d.prefs.Scale == 0 {
		return defaultAppPreferences()
	}
	return d.prefs
}

func (d *nativeWindow) preferenceDPI() int32 {
	return max(1, (d.systemDPI*d.preferences().Scale+50)/100)
}

func (d *nativeWindow) restorePreferences(dir, themeOverride string) {
	if dir != "" {
		d.prefsPath = filepath.Join(dir, "settings.json")
	}
	var err error
	d.prefs, err = loadAppPreferences(d.prefsPath)
	if err != nil {
		// Opening the app must still work if a preferences file is damaged.
		d.app.setToast("读取设置失败，已使用默认值")
		d.prefsLoadFailed = true
	}
	d.app.sqlTimeoutSec = d.prefs.QueryTimeout
	if d.prefs.ExplorerPage != explorerPageSize {
		d.explorerPageLimit = d.prefs.ExplorerPage
	}
	theme := supportedPreference(themeOverride, d.prefs.Theme, "light", "dark")
	d.app.theme = themeWithAccent(theme == "dark", d.prefs.Accent)
	d.systemDPI = d.dpi
	d.dpi = d.preferenceDPI()
}

func (d *nativeWindow) applyPreferences(next appPreferences) error {
	old := d.preferences()
	next = next.normalized()
	if d.prefsLoadFailed {
		return fmt.Errorf("设置文件无法读取，请修复文件后重新启动")
	}
	if err := saveAppPreferences(d.prefsPath, next); err != nil {
		return err
	}
	d.prefs = next
	d.app.sqlTimeoutSec = next.QueryTimeout
	d.explorerPageLimit = next.ExplorerPage
	if old.Theme != next.Theme || old.Accent != next.Accent {
		d.ApplyThemeAtomic(next.Theme == "dark")
	}
	if old.Scale != next.Scale && d.systemDPI != 0 {
		d.closeThemePopups()
		d.rebuildPreferenceDPI()
	}
	if old.SSHFont != next.SSHFont || old.SSHSize != next.SSHSize {
		d.releaseSSHPreferenceFont()
	}
	if old.EditorFont != next.EditorFont || old.EditorSize != next.EditorSize ||
		old.EditorAutoIndent != next.EditorAutoIndent || old.EditorWrap != next.EditorWrap {
		for _, pane := range d.panes {
			d.configureEditorPreferences(pane)
		}
	}
	d.invalidate()
	return nil
}

func (d *nativeWindow) preferenceRowHeight(base int32) int32 {
	switch d.preferences().Density {
	case "compact":
		base -= 4
	case "spacious":
		base += 4
	}
	return d.px(base)
}
