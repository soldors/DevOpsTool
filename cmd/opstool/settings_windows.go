package main

// settings_windows.go · 设置模型、持久化与运行时应用。
//
// 设置保存到 %APPDATA%\OpsTool\settings.json；工作区/审计文件仍由 live workbench
// 的 data-dir 管理。所有写入走临时文件 + Sync + Rename。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"golang.org/x/sys/windows"

	"opstool/internal/core/atomicfile"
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
	ReadOnlyProtectionOff   ReadOnlyPolicy = "off"
)

// AppSettings 是设置弹窗与运行态共享的唯一配置模型。
// 字段保持值类型，snapshot 可直接赋值做到深拷贝。
type AppSettings struct {
	LocalOracle                 localOraclePolicy `json:"localOracle"`
	HomePins                    string            `json:"homePins,omitempty"`
	Startup                     string            `json:"startup,omitempty"`
	Version                     int               `json:"version"`
	Theme                       string            `json:"theme"`
	Accent                      AccentMode        `json:"accent"`
	UIScale                     int               `json:"uiScale"`
	FontRendering               FontRenderingMode `json:"fontRendering"`
	EditorFont                  string            `json:"editorFont"`
	EditorFontSize              int               `json:"editorFontSize"`
	TabWidth                    int               `json:"tabWidth"`
	ShowLineNumbers             bool              `json:"showLineNumbers"`
	AutoComplete                bool              `json:"autoComplete"`
	WordWrap                    bool              `json:"wordWrap"`
	EditorDirectWrite           bool              `json:"editorDirectWrite"`
	TimeoutSec                  int               `json:"timeoutSec"`
	MaxRows                     int               `json:"maxRows"`
	ReadOnlyPolicy              ReadOnlyPolicy    `json:"readOnlyPolicy"`
	CloseConfirm                bool              `json:"closeConfirm"`
	AllowMultipleInstances      bool              `json:"allowMultipleInstances"`
	DownloadDir                 string            `json:"downloadDir"`
	ExplorerPage                int               `json:"explorerPage"`
	SSHAutoReconnect            bool              `json:"sshAutoReconnect"`
	SSHRemoteMonitor            bool              `json:"sshRemoteMonitor"`
	SSHRemoteMonitorIntervalSec int               `json:"sshRemoteMonitorIntervalSec"`
	SSHLogAutoRecord            bool              `json:"sshLogAutoRecord"`
	SSHLogRawANSI               bool              `json:"sshLogRawANSI"`
	SSHLogDir                   string            `json:"sshLogDir,omitempty"`
	SSHTermTheme                string            `json:"sshTermTheme,omitempty"`
	SSHTermFont                 string            `json:"sshTermFont,omitempty"`
	SSHTermFontSize             int               `json:"sshTermFontSize,omitempty"`
	SSHBlurCursorStyle          string            `json:"sshBlurCursorStyle,omitempty"`
	SSHCursorStyle              string            `json:"sshCursorStyle,omitempty"`
	SSHScrollbackLines          int               `json:"sshScrollbackLines,omitempty"`
	SSHKeywordHighlight         bool              `json:"sshKeywordHighlight,omitempty"`
	// SSHTermColor 是终端文本色彩总开关：关闭后终端以纯单色显示（忽略远端 ANSI
	// 前/背景色与客户端关键词补色，仅保留选区、查找命中、反显与粗体/下划线语义）。
	// 始终写盘，保证显式关闭不会被缺省值覆盖。
	SSHTermColor bool `json:"sshTermColor"`
	// SSHKeepaliveSec 是 SSH 心跳保活间隔（秒）：0=关闭，15/30/60/120；缺省 30。
	SSHKeepaliveSec int `json:"sshKeepaliveSec"`
}

const (
	settingsVersion        = 4
	sshKeepaliveDefaultSec = 30
)

// sshKeepaliveAllowed 报告秒数是否属于合法心跳间隔选项。
func sshKeepaliveAllowed(sec int) bool {
	switch sec {
	case 0, 15, 30, 60, 120:
		return true
	}
	return false
}

// defaultSSHLogDir 返回 SSH 会话日志默认目录：与工作区数据目录同源的
// %LOCALAPPDATA%\OpsTool\workbench\ssh_logs（无法读取时退回配置目录）。
func defaultSSHLogDir() string {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		if cfg, err := os.UserConfigDir(); err == nil {
			dir = cfg
		}
	}
	return filepath.Join(dir, "OpsTool", "workbench", "ssh_logs")
}

func defaultSettings() AppSettings {
	downloads := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		downloads = filepath.Join(home, "Downloads")
	}
	return AppSettings{
		LocalOracle: localOraclePolicy{Mode: "all"}, Version: settingsVersion, Theme: "light", Accent: AccentIndigo, UIScale: 100,
		FontRendering: FontRenderingStandard, EditorFont: "Cascadia Mono", EditorFontSize: 13,
		TabWidth: 2, ShowLineNumbers: true, AutoComplete: true, WordWrap: false, EditorDirectWrite: false,
		TimeoutSec: 30, MaxRows: 5000, ReadOnlyPolicy: ReadOnlyDefaultReadOnly,
		CloseConfirm: true, DownloadDir: downloads, ExplorerPage: explorerPageSize,
		SSHAutoReconnect: true, SSHTermTheme: "follow", SSHTermFont: "", SSHTermFontSize: 13,
		SSHCursorStyle: "block", SSHBlurCursorStyle: "block", SSHScrollbackLines: 10000,
		SSHKeywordHighlight: true, SSHTermColor: true,
		SSHKeepaliveSec:             sshKeepaliveDefaultSec,
		SSHRemoteMonitorIntervalSec: 3, SSHLogDir: defaultSSHLogDir(),
	}
}

func (s AppSettings) normalized() AppSettings {
	def := defaultSettings()
	s.LocalOracle = s.LocalOracle.normalized()
	oldVersion := s.Version
	if oldVersion < 2 {
		// v1 没有 SSHAutoReconnect；迁移时默认开启，避免旧用户升级后重连被静默关闭。
		s.SSHAutoReconnect = true
	}
	if oldVersion < 3 {
		// v2 及更旧配置没有 sshKeepaliveSec 字段：缺省迁移为 30 秒（显式 0 仍可关闭）。
		s.SSHKeepaliveSec = sshKeepaliveDefaultSec
		s.SSHLogAutoRecord = false
		s.SSHLogRawANSI = false
	}
	if oldVersion < 4 {
		// v3 及更旧配置没有 sshTermColor 字段：迁移时默认开启，避免老用户升级后
		// 因 JSON 反序列化得到 false 而终端意外失色。
		s.SSHTermColor = true
	}
	s.Version = settingsVersion
	if !sshKeepaliveAllowed(s.SSHKeepaliveSec) {
		s.SSHKeepaliveSec = sshKeepaliveDefaultSec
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
	case -1, 30, 60, 120, 300, 600:
	default:
		s.TimeoutSec = 30
	}
	switch s.MaxRows {
	case 0, 500, 1000, 5000, 10000:
	default:
		s.MaxRows = 5000
	}
	switch s.ReadOnlyPolicy {
	case ReadOnlyDefaultWritable, ReadOnlyDefaultReadOnly, ReadOnlyForceLocked, ReadOnlyProtectionOff:
	default:
		s.ReadOnlyPolicy = ReadOnlyDefaultReadOnly
	}
	if strings.TrimSpace(s.DownloadDir) == "" {
		s.DownloadDir = def.DownloadDir
	} else {
		s.DownloadDir = filepath.Clean(strings.TrimSpace(s.DownloadDir))
	}
	switch s.ExplorerPage {
	case 50, 100, 200, 500, -1:
	default:
		s.ExplorerPage = def.ExplorerPage
	}
	// 远程监控刷新间隔仅允许 3/5/10 秒；旧版本配置缺省或非法值回落 3 秒。
	switch s.SSHRemoteMonitorIntervalSec {
	case 3, 5, 10:
	default:
		s.SSHRemoteMonitorIntervalSec = def.SSHRemoteMonitorIntervalSec
	}
	if strings.TrimSpace(s.SSHLogDir) == "" {
		s.SSHLogDir = def.SSHLogDir
	} else {
		s.SSHLogDir = filepath.Clean(strings.TrimSpace(s.SSHLogDir))
	}
	switch s.SSHTermTheme {
	case "follow", "one-dark", "dracula", "tokyo-night", "solarized-dark", "light-classic":
	default:
		s.SSHTermTheme = def.SSHTermTheme
	}
	if s.SSHTermFontSize < 11 || s.SSHTermFontSize > 20 {
		s.SSHTermFontSize = def.SSHTermFontSize
	}
	for _, style := range []*string{&s.SSHCursorStyle, &s.SSHBlurCursorStyle} {
		switch *style {
		case "block", "outline", "bar", "underline":
		default:
			*style = "block"
		}
	}
	switch s.SSHScrollbackLines {
	case 5000, 10000, 20000, 50000:
	default:
		s.SSHScrollbackLines = def.SSHScrollbackLines
	}
	return s
}

// SettingsDirtyDiff 逐字段比较草稿与已应用快照，避免结构体新增字段后
// 某条 UI 路径仍使用旧的整体比较而漏判。
func SettingsDirtyDiff(draft, snapshot AppSettings) bool {
	return draft.Version != snapshot.Version ||
		draft.Theme != snapshot.Theme ||
		draft.Accent != snapshot.Accent ||
		draft.UIScale != snapshot.UIScale ||
		draft.FontRendering != snapshot.FontRendering ||
		draft.EditorFont != snapshot.EditorFont ||
		draft.EditorFontSize != snapshot.EditorFontSize ||
		draft.TabWidth != snapshot.TabWidth ||
		draft.ShowLineNumbers != snapshot.ShowLineNumbers ||
		draft.AutoComplete != snapshot.AutoComplete ||
		draft.WordWrap != snapshot.WordWrap ||
		draft.EditorDirectWrite != snapshot.EditorDirectWrite ||
		draft.TimeoutSec != snapshot.TimeoutSec ||
		draft.MaxRows != snapshot.MaxRows ||
		draft.ReadOnlyPolicy != snapshot.ReadOnlyPolicy ||
		draft.CloseConfirm != snapshot.CloseConfirm ||
		draft.AllowMultipleInstances != snapshot.AllowMultipleInstances ||
		draft.DownloadDir != snapshot.DownloadDir ||
		draft.ExplorerPage != snapshot.ExplorerPage ||
		draft.LocalOracle != snapshot.LocalOracle ||
		draft.SSHAutoReconnect != snapshot.SSHAutoReconnect ||
		draft.SSHRemoteMonitor != snapshot.SSHRemoteMonitor ||
		draft.SSHRemoteMonitorIntervalSec != snapshot.SSHRemoteMonitorIntervalSec ||
		draft.SSHLogAutoRecord != snapshot.SSHLogAutoRecord ||
		draft.SSHLogRawANSI != snapshot.SSHLogRawANSI ||
		draft.SSHLogDir != snapshot.SSHLogDir ||
		draft.SSHTermTheme != snapshot.SSHTermTheme ||
		draft.SSHTermFont != snapshot.SSHTermFont ||
		draft.SSHTermFontSize != snapshot.SSHTermFontSize ||
		draft.SSHCursorStyle != snapshot.SSHCursorStyle ||
		draft.SSHBlurCursorStyle != snapshot.SSHBlurCursorStyle ||
		draft.SSHScrollbackLines != snapshot.SSHScrollbackLines ||
		draft.SSHKeywordHighlight != snapshot.SSHKeywordHighlight ||
		draft.SSHTermColor != snapshot.SSHTermColor ||
		draft.SSHKeepaliveSec != snapshot.SSHKeepaliveSec
}

// ResolveWorkbenchDir 返回设置页显示的工作区目录。
func ResolveWorkbenchDir(base string) string {
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return filepath.Clean(base)
}

func (d *nativeWindow) workbenchDir() string { return ResolveWorkbenchDir(d.workspaceSettingsDir()) }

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
	// 模板预置随版本新增的布尔默认值：旧文件缺字段时保持「开启」，显式 false 仍可读入。
	s := AppSettings{SSHKeepaliveSec: sshKeepaliveDefaultSec, SSHTermColor: true}
	if json.Unmarshal(raw, &s) != nil {
		return def
	}
	return s.normalized()
}

func saveSettingsFile(path string, s AppSettings) error {
	if path == "" {
		return errors.New("settings: Windows user config directory unavailable")
	}
	s = s.normalized()
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return atomicfile.Replace(tmp, path)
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

// ResolveEditorPreviewFont 返回预览应实际创建的字体族；第二个返回值非空表示
// 请求字体缺失时使用的回退族。Win7 无 Cascadia Mono 时走 Consolas/ Courier New。
func ResolveEditorPreviewFont(settings AppSettings) (string, string) {
	requested := strings.TrimSpace(settings.EditorFont)
	if requested == "" {
		requested = defaultSettings().EditorFont
	}
	installed := loadInstalledFonts()
	if len(installed) == 0 {
		return requested, ""
	}
	if installed[strings.ToLower(requested)] {
		return requested, ""
	}
	for _, candidate := range []string{"Consolas", "Courier New", "Lucida Console"} {
		if installed[strings.ToLower(candidate)] {
			return candidate, requested
		}
	}
	return "Courier New", requested
}

func formatTimeoutSeconds(sec int) string {
	if sec <= 0 {
		sec = 30
	}
	return itoaSmall(sec) + "s"
}

// settingsTimeoutSeconds 返回执行超时秒数：
//   - >0：具体秒数；
//   - <0（约定 -1）：不限（不设截止时间）；
//   - 0：未设置，回落默认 30s。
func (d *nativeWindow) settingsTimeoutSeconds() int {
	if d != nil && d.app != nil {
		if v := d.app.settings.TimeoutSec; v != 0 {
			return v
		}
	}
	return 30
}

// queryTimeoutUnlimited 表示用户在「执行超时」里选择了「不限」。
func (d *nativeWindow) queryTimeoutUnlimited() bool {
	return d != nil && d.app != nil && d.app.settings.TimeoutSec < 0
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
func (d *nativeWindow) loadSettings(s AppSettings) {
	if d.app.settings.SSHKeepaliveSec != s.SSHKeepaliveSec && d.sshLive != nil {
		d.sshLive.updateKeepalive(s.SSHKeepaliveSec)
	}
	d.app.settings = s
	d.app.sqlTimeoutSec = s.TimeoutSec
	d.explorerPageLimit = s.ExplorerPage
	d.app.theme = newThemeAccent(s.Theme == "dark", s.Accent)
}

// settingsPersist 是设置写盘的唯一入口：测试可替换它以避免污染真实用户配置。
var settingsPersist = func(path string, s AppSettings) error { return saveSettingsFile(path, s) }

// saveSettingsChanges serializes changes from different OpsTool instances.
// Each window saves only the fields it edited, so unrelated changes in an older
// window cannot overwrite a newer preference.
func saveSettingsChanges(before, after AppSettings) error {
	path := settingsPath()
	if path == "" {
		return errors.New("settings: Windows user config directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	handle := windows.Handle(lock.Fd())
	var region windows.Overlapped
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region); err != nil {
		return err
	}
	defer windows.UnlockFileEx(handle, 0, 1, 0, &region)
	current := loadSettingsFile(path)
	target := reflect.ValueOf(&current).Elem()
	oldFields, newFields := reflect.ValueOf(before.normalized()), reflect.ValueOf(after.normalized())
	for i := range target.NumField() {
		if !oldFields.Field(i).Equal(newFields.Field(i)) {
			target.Field(i).Set(newFields.Field(i))
		}
	}
	return settingsPersist(path, current)
}

// applyLoadedSettings 在启动/预览/回滚时把完整设置同步到运行态。
func (d *nativeWindow) applyLoadedSettings(s AppSettings) bool {
	if d == nil || d.app == nil {
		return false
	}
	s = s.normalized()
	changedAppearance := d.app.theme.dark != (s.Theme == "dark") || d.app.theme.accent != s.Accent
	oldRendering := d.app.settings.FontRendering
	if d.app.settings.SSHKeepaliveSec != s.SSHKeepaliveSec && d.sshLive != nil {
		d.sshLive.updateKeepalive(s.SSHKeepaliveSec)
	}
	oldPolicy := d.app.settings.LocalOracle
	d.app.settings = s
	if oldPolicy.normalized() != s.LocalOracle {
		d.applyLocalOraclePolicy(s.LocalOracle)
	}
	d.app.sqlTimeoutSec = s.TimeoutSec
	d.explorerPageLimit = s.ExplorerPage
	if changedAppearance {
		d.applyAppearanceAtomic(themeModeForSettings(s), s.Accent)
	}
	if oldRendering != s.FontRendering {
		d.applyFontRendering(s.FontRendering)
	}
	d.applyUIScale(s.UIScale)
	d.applyEditorSettings(s)
	// 刷新间隔等设置变化时同步监控生命周期（仅对已开启监控的会话生效）。
	d.syncSSHRemoteMonitors()
	return changedAppearance
}

// applyFontRendering rebuilds the painter fonts under the requested lfQuality
// so the "字体渲染" choice takes effect immediately across the main window.
func (d *nativeWindow) applyFontRendering(mode FontRenderingMode) {
	if d == nil || d.painter.text == 0 {
		return
	}
	quality := fontRenderingQuality(mode)
	if d.painter.fontQuality == quality {
		return
	}
	d.painter.rebuildFontQuality(d.dpi, quality)
	d.releaseSSHPreferenceFont()
	d.refreshSidebarFilterFonts()
	d.relayout()
}

// applyEditorSettingsToPane 把当前设置应用到单个物理编辑器面板。
func (d *nativeWindow) applyEditorSettingsToPane(pane *editor.Pane, s AppSettings) {
	if pane == nil {
		return
	}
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
	pane.SetEditorOptions(editor.Options{
		Font: font, FontSize: s.EditorFontSize, TabWidth: s.TabWidth,
		LineNumbers: s.ShowLineNumbers, WordWrap: s.WordWrap, FontQuality: quality,
	})
	targetTech := editor.TechnologyDefault
	if s.EditorDirectWrite {
		targetTech = editor.TechnologyDirectWrite
	}
	if pane.Technology() != targetTech {
		pane.SetTechnology(targetTech)
		pane.ApplyTheme(d.app.theme.dark, d.dpi)
	}
	d.applyPaneAccent(pane)
}

// A design tab hides the shared SQL pane and clears the active tab mapping.
// Keep the hidden pane in sync with appearance changes as well.
func (d *nativeWindow) sqlEditorPanes(yield func(*editor.Pane) bool) {
	seen := false
	for _, pane := range d.panes {
		if pane == d.sqlPane {
			seen = true
		}
		if pane != nil && !yield(pane) {
			return
		}
	}
	if d.sqlPane != nil && !seen {
		yield(d.sqlPane)
	}
}

func (d *nativeWindow) applyEditorSettings(s AppSettings) {
	for pane := range d.sqlEditorPanes {
		d.applyEditorSettingsToPane(pane, s)
	}
	if d.sftpEditor != nil && d.sftpEditor.pane != nil {
		d.applyEditorSettingsToPane(d.sftpEditor.pane, s)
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
	for pane := range d.sqlEditorPanes {
		pane.ApplyTheme(d.app.theme.dark, next)
		d.applyPaneAccent(pane)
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

// settingsSSHLogDir 返回会话日志实际输出目录（优先已保存设置，空值走默认）。
func (d *nativeWindow) settingsSSHLogDir() string {
	if d != nil && d.app != nil && strings.TrimSpace(d.app.settings.SSHLogDir) != "" {
		return d.app.settings.SSHLogDir
	}
	return defaultSSHLogDir()
}
