package main

// settings_windows.go · 设置模型、持久化与运行时应用。
//
// 设置保存到 %APPDATA%\OpsTool\settings.json；工作区/审计文件仍由 live workbench
// 的 data-dir 管理。所有写入走临时文件 + Sync + Rename。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/editor"
)

type AccentMode string

const (
	AccentIndigo AccentMode = "indigo"
	AccentBlue   AccentMode = "blue"
	AccentGreen  AccentMode = "green"
)

type FontRenderingMode string

const (
	FontRenderingSoft     FontRenderingMode = "soft"
	FontRenderingStandard FontRenderingMode = "standard"
	FontRenderingSharp    FontRenderingMode = "sharp"
)

type ReadOnlyPolicy string

const (
	ReadOnlyDefaultWritable ReadOnlyPolicy = "writable"
	ReadOnlyDefaultReadOnly ReadOnlyPolicy = "readonly"
	ReadOnlyForceLocked     ReadOnlyPolicy = "locked"
)

// AppSettings 是设置弹窗与运行态共享的唯一配置模型。
// 字段保持值类型，snapshot 可直接赋值做到深拷贝。
type AppSettings struct {
	Version         int               `json:"version"`
	Theme           string            `json:"theme"`
	Accent          AccentMode        `json:"accent"`
	UIScale         int               `json:"uiScale"`
	FontRendering   FontRenderingMode `json:"fontRendering"`
	EditorFont      string            `json:"editorFont"`
	EditorFontSize  int               `json:"editorFontSize"`
	TabWidth        int               `json:"tabWidth"`
	ShowLineNumbers bool              `json:"showLineNumbers"`
	AutoComplete    bool              `json:"autoComplete"`
	WordWrap        bool              `json:"wordWrap"`
	TimeoutSec      int               `json:"timeoutSec"`
	MaxRows         int               `json:"maxRows"`
	ReadOnlyPolicy  ReadOnlyPolicy    `json:"readOnlyPolicy"`
	CloseConfirm    bool              `json:"closeConfirm"`
	DownloadDir     string            `json:"downloadDir"`
	ExplorerPage    int               `json:"explorerPage"`
}

const settingsVersion = 1

func defaultSettings() AppSettings {
	downloads := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		downloads = filepath.Join(home, "Downloads")
	}
	return AppSettings{
		Version: settingsVersion, Theme: "light", Accent: AccentIndigo, UIScale: 100,
		FontRendering: FontRenderingStandard, EditorFont: "Cascadia Mono", EditorFontSize: 13,
		TabWidth: 2, ShowLineNumbers: true, AutoComplete: true, WordWrap: false,
		TimeoutSec: 30, MaxRows: 5000, ReadOnlyPolicy: ReadOnlyDefaultReadOnly,
		CloseConfirm: true, DownloadDir: downloads, ExplorerPage: explorerPageSize,
	}
}

func (s AppSettings) normalized() AppSettings {
	def := defaultSettings()
	if s.Version <= 0 {
		s.Version = settingsVersion
	}
	if s.Theme != "dark" {
		s.Theme = "light"
	}
	switch s.Accent {
	case AccentBlue, AccentGreen, AccentIndigo:
	default:
		s.Accent = def.Accent
	}
	switch s.UIScale {
	case 100, 125, 150, 200:
	default:
		s.UIScale = 100
	}
	switch s.FontRendering {
	case FontRenderingSoft, FontRenderingStandard, FontRenderingSharp:
	default:
		s.FontRendering = FontRenderingStandard
	}
	if strings.TrimSpace(s.EditorFont) == "" {
		s.EditorFont = def.EditorFont
	}
	switch s.EditorFontSize {
	case 12, 13, 14, 16:
	default:
		s.EditorFontSize = 13
	}
	if s.TabWidth != 4 {
		s.TabWidth = 2
	}
	switch s.TimeoutSec {
	case 30, 60, 120, 300, 600:
	default:
		s.TimeoutSec = 30
	}
	switch s.MaxRows {
	case 0, 500, 1000, 5000, 10000:
	default:
		s.MaxRows = 5000
	}
	switch s.ReadOnlyPolicy {
	case ReadOnlyDefaultWritable, ReadOnlyDefaultReadOnly, ReadOnlyForceLocked:
	default:
		s.ReadOnlyPolicy = ReadOnlyDefaultReadOnly
	}
	if strings.TrimSpace(s.DownloadDir) == "" {
		s.DownloadDir = def.DownloadDir
	}
	switch s.ExplorerPage {
	case 50, 100, 200, 500, -1:
	default:
		s.ExplorerPage = def.ExplorerPage
	}
	return s
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "OpsTool", "settings.json")
}

func loadSettingsFile(path string) AppSettings {
	def := defaultSettings()
	if path == "" {
		return def
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	var s AppSettings
	if json.Unmarshal(raw, &s) != nil {
		return def
	}
	return s.normalized()
}

func saveSettingsFile(path string, s AppSettings) error {
	if path == "" {
		return nil
	}
	s = s.normalized()
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// fontFallbackLabel 在所选字体缺失时返回实际回退字体名；已安装返回空串。
func fontFallbackLabel(settings AppSettings) string {
	font := strings.TrimSpace(settings.EditorFont)
	if font == "" {
		return ""
	}
	installed := loadInstalledFonts()
	if len(installed) == 0 {
		return ""
	}
	if installed[strings.ToLower(font)] {
		return ""
	}
	for _, candidate := range []string{"Consolas", "Courier New", "Lucida Console"} {
		if installed[strings.ToLower(candidate)] {
			return candidate
		}
	}
	return "系统等宽字体"
}

func formatTimeoutSeconds(sec int) string {
	if sec <= 0 {
		sec = 30
	}
	return itoaSmall(sec) + "s"
}

func (d *nativeWindow) settingsTimeoutSeconds() int {
	if d != nil && d.app != nil && d.app.settings.TimeoutSec > 0 {
		return d.app.settings.TimeoutSec
	}
	return 30
}

func itoaSmall(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func itoaOr(n, fallback int) string {
	if n == 0 {
		if fallback != 0 {
			return itoaSmall(fallback)
		}
		return "0"
	}
	return itoaSmall(n)
}

func formatMaxRows(rows int) string {
	if rows <= 0 {
		return "不限"
	}
	switch rows {
	case 500:
		return "500 行"
	case 1000:
		return "1,000 行"
	case 5000:
		return "5,000 行"
	case 10000:
		return "10,000 行"
	}
	return itoaSmall(rows) + " 行"
}

func themeModeForSettings(s AppSettings) ThemeMode {
	if s.Theme == "dark" {
		return ThemeDark
	}
	return ThemeLight
}

// loadSettings 只读取配置；运行时应用在 painter/编辑器就绪后执行。
func (d *nativeWindow) loadSettings() {
	if d == nil || d.app == nil {
		return
	}
	s := loadSettingsFile(settingsPath())
	d.app.settings = s
	d.app.sqlTimeoutSec = s.TimeoutSec
	d.explorerPageLimit = s.ExplorerPage
	d.app.theme = newThemeAccent(s.Theme == "dark", s.Accent)
}

func (d *nativeWindow) saveSettings() error {
	if d == nil || d.app == nil {
		return nil
	}
	return saveSettingsFile(settingsPath(), d.app.settings.normalized())
}

// applyLoadedSettings 在启动/预览/回滚时把完整设置同步到运行态。
func (d *nativeWindow) applyLoadedSettings(s AppSettings) bool {
	if d == nil || d.app == nil {
		return false
	}
	s = s.normalized()
	changedAppearance := d.app.theme.dark != (s.Theme == "dark") || d.app.theme.accent != s.Accent
	d.app.settings = s
	d.app.sqlTimeoutSec = s.TimeoutSec
	d.explorerPageLimit = s.ExplorerPage
	if changedAppearance {
		d.applyAppearanceAtomic(themeModeForSettings(s), s.Accent)
	}
	d.applyUIScale(s.UIScale)
	d.applyEditorSettings(s)
	return changedAppearance
}

func (d *nativeWindow) applyEditorSettings(s AppSettings) {
	quality := 3
	switch s.FontRendering {
	case FontRenderingSoft:
		quality = 2
	case FontRenderingSharp:
		quality = 1
	}
	font := s.EditorFont
	if fontFallbackLabel(s) != "" {
		font = pickAvailable([]string{s.EditorFont, "Consolas", "Courier New"})
	}
	for _, pane := range d.panes {
		if pane == nil {
			continue
		}
		pane.SetEditorOptions(editor.Options{
			Font: font, FontSize: s.EditorFontSize, TabWidth: s.TabWidth,
			LineNumbers: s.ShowLineNumbers, WordWrap: s.WordWrap, FontQuality: quality,
		})
		d.applyPaneAccent(pane)
	}
}

func (d *nativeWindow) applyPaneAccent(pane *editor.Pane) {
	if pane == nil {
		return
	}
	t := d.activeTheme()
	pane.SetAccent(t.Accent, t.AccentSoft)
}

// applyUIScale 以启动 DPI 为基线，按设置缩放整个工作台。只改逻辑 DPI，
// 不改窗口物理尺寸；用于设置内的真实即时缩放预览。
func (d *nativeWindow) applyUIScale(percent int) {
	if d == nil {
		return
	}
	if d.baseDPI <= 0 {
		d.baseDPI = d.dpi
	}
	if percent != 100 && percent != 125 && percent != 150 && percent != 200 {
		percent = 100
	}
	next := (d.baseDPI*int32(percent) + 50) / 100
	if next < 96 {
		next = 96
	}
	if next == d.dpi {
		return
	}
	d.dpi = next
	gDPI = next
	if d.painter.text != 0 {
		d.painter.rebuildFonts(next)
	}
	d.releaseSSHPreferenceFont()
	for _, pane := range d.panes {
		if pane != nil {
			pane.ApplyTheme(d.app.theme.dark, next)
		}
	}
	d.applyEditorSettings(d.app.settings)
	d.relayout()
}

func (d *nativeWindow) workspaceSettingsDir() string {
	if d != nil && d.liveDataDir != "" {
		return d.liveDataDir
	}
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		if cfg, err := os.UserConfigDir(); err == nil {
			dir = cfg
		}
	}
	return filepath.Join(dir, "OpsTool", "workbench")
}

func (d *nativeWindow) settingsDownloadDir() string {
	if d != nil && d.app != nil && strings.TrimSpace(d.app.settings.DownloadDir) != "" {
		return d.app.settings.DownloadDir
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Downloads")
	}
	return d.workspaceSettingsDir()
}
