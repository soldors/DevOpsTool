package main

// zz_ssh_p2_log_template_zmodem_test.go · P2-4 会话录制 / 片段模板 / ZMODEM UI 回归。

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func sshP2WaitFor(t *testing.T, d *nativeWindow, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		d.drainPending()
		if time.Now().After(deadline) {
			t.Fatal("condition not reached before timeout")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func sshP2ResetHooks(t *testing.T) {
	t.Helper()
	oldRaw, oldPick, oldOverwrite, oldStart := sshZmodemRawWriteHook, sshZmodemPickFile, sshZmodemOverwriteConfirmHook, sshZmodemStartHook
	oldWrite, oldWriteSession := sshTestWriteHook, sshTestWriteSessionHook
	t.Cleanup(func() {
		sshZmodemRawWriteHook, sshZmodemPickFile, sshZmodemOverwriteConfirmHook, sshZmodemStartHook = oldRaw, oldPick, oldOverwrite, oldStart
		sshTestWriteHook, sshTestWriteSessionHook = oldWrite, oldWriteSession
	})
}

func sshP2SaveSnippet(t *testing.T, d *nativeWindow, name, command, group string, autoEnter bool) string {
	t.Helper()
	if !d.saveSSHSnippetFull("", name, command, group, autoEnter) {
		t.Fatalf("save snippet %q failed", name)
	}
	snippets := d.app.ssh.sidebar.Snippets
	if len(snippets) == 0 {
		t.Fatal("snippet was not appended")
	}
	item := snippets[len(snippets)-1]
	if item.Name != name || item.Command != command || item.Group != group || item.AutoEnter != autoEnter {
		t.Fatalf("saved snippet mismatch: %+v", item)
	}
	return item.ID
}

func TestSSHP2LogSettingsDefaultsPersistAndReset(t *testing.T) {
	def := defaultSettings()
	if def.SSHLogAutoRecord || def.SSHLogRawANSI {
		t.Fatalf("defaults must be opt-in/clean: %+v", def)
	}
	if def.SSHLogDir == "" || !strings.HasSuffix(filepath.Clean(def.SSHLogDir), filepath.Join("OpsTool", "workbench", "ssh_logs")) {
		t.Fatalf("unexpected default log dir %q", def.SSHLogDir)
	}
	// v1 -> v3 迁移：默认不录制、清空目录回落默认值。
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"theme":"light"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFile(path)
	if got.Version != settingsVersion || got.SSHLogAutoRecord || got.SSHLogRawANSI || got.SSHLogDir != def.SSHLogDir {
		t.Fatalf("migrated settings=%+v", got)
	}
	// 脏检查覆盖新增字段。
	for _, tc := range []struct {
		name string
		edit func(*AppSettings)
	}{
		{"auto", func(s *AppSettings) { s.SSHLogAutoRecord = true }},
		{"raw", func(s *AppSettings) { s.SSHLogRawANSI = true }},
		{"dir", func(s *AppSettings) { s.SSHLogDir = filepath.Join(t.TempDir(), "logs") }},
	} {
		draft := defaultSettings()
		tc.edit(&draft)
		if !SettingsDirtyDiff(draft, defaultSettings()) {
			t.Fatalf("%s change not detected as dirty", tc.name)
		}
	}
	if cleaned := (AppSettings{Version: 3, SSHLogDir: "  "}).normalized(); cleaned.SSHLogDir != def.SSHLogDir {
		t.Fatalf("blank log dir not normalized: %q", cleaned.SSHLogDir)
	}

	// 设置弹窗：开关/格式段立即持久化。
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}
	d.settingsModalToggle("sshlogauto")
	if !d.settingsDlg.working.SSHLogAutoRecord || !d.app.settings.SSHLogAutoRecord {
		t.Fatal("auto-record toggle was not applied")
	}
	if !loadSettingsFile(settingsPath()).SSHLogAutoRecord {
		t.Fatal("auto-record toggle was not persisted")
	}
	d.settingsModalSegment(settingsHit{id: "seg:sshlogformat:raw"})
	if !d.settingsDlg.working.SSHLogRawANSI || !loadSettingsFile(settingsPath()).SSHLogRawANSI {
		t.Fatal("raw ANSI choice was not persisted")
	}
	if page := defaultSettingsForPage(3, d.settingsDlg.working); page.SSHLogAutoRecord || page.SSHLogRawANSI || page.SSHLogDir != def.SSHLogDir {
		t.Fatalf("SSH page reset did not restore log defaults: %+v", page)
	}
}

func TestSSHP2LogRecorderStartsWritesAndCloses(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	d.app.settings = defaultSettings()
	logDir := t.TempDir()
	d.app.settings.SSHLogDir = logDir
	d.app.settings.SSHLogRawANSI = false
	store, err := audit.Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := audit.NewService(store)
	d.live = &liveWorkbench{records: svc}
	t.Cleanup(func() { d.sshStopAllRecordings(); d.live = nil })

	sess := sshP2Session(t, d, "h1")
	if !d.sshStartRecording(sess) || !sshRecordingActive(sess) {
		t.Fatal("recorder did not start")
	}
	if !d.sshStartRecording(sess) {
		t.Fatal("second start must be idempotent")
	}
	path := sess.recordPath
	if path == "" || !strings.HasPrefix(path, logDir) {
		t.Fatalf("unexpected log path %q", path)
	}
	d.sshFeedOutputToTerminal(sess, []byte("hello \x1b[31mred\x1b[0m\r\nworld\r\n"))
	// 关闭会话：录制落盘并写审计。
	d.closeSSHSession(d.sshSessionIndexByID(sess.id))
	if sshRecordingActive(sess) {
		t.Fatal("recorder still active after session close")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("log file not readable: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "hello red") || !strings.Contains(text, "world") {
		t.Fatalf("clean log body=%q", text)
	}
	if strings.Contains(text, "\x1b[") {
		t.Fatalf("ANSI not stripped in clean mode: %q", text)
	}
	if !strings.HasPrefix(text, "[") || strings.Count(text, "\n") < 2 {
		t.Fatalf("clean log is not timestamped per line: %q", text)
	}
	// 审计：开始与结束均带日志路径。
	recs, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	startOK, endOK := false, false
	for _, rec := range recs {
		if rec.Action == "ssh-session-record-start" && rec.State == "started" && strings.Contains(rec.Message, path) {
			startOK = true
		}
		if rec.Action == "ssh-session-record-end" && rec.State == "succeeded" &&
			strings.Contains(rec.Message, path) && rec.Counts["bytes"] > 0 {
			endOK = true
		}
	}
	if !startOK || !endOK {
		t.Fatalf("record start/end audit missing: %+v", recs)
	}
	// 重复停止幂等。
	d.sshStopRecording(sess)

	// 自动录制：新会话连接即开始，且重复连接不重建记录器。
	d.app.settings.SSHLogAutoRecord = true
	d.newSSHSession("h2")
	autoSess := d.app.ssh.activeSession()
	autoSess.status = sshConnected
	d.sshConnectionReady(autoSess, *d.sshHostByID("h2"))
	if !sshRecordingActive(autoSess) {
		t.Fatal("auto-record did not start for new connected session")
	}
	autoPath := autoSess.recordPath
	d.sshConnectionReady(autoSess, *d.sshHostByID("h2"))
	if autoSess.recordPath != autoPath {
		t.Fatal("auto-record restarted an existing recorder")
	}
	d.sshStopRecording(autoSess)

	// Raw ANSI 模式原样写入、不加时间戳。
	d.app.settings.SSHLogAutoRecord = false
	d.app.settings.SSHLogRawANSI = true
	d.newSSHSession("h1")
	rawSess := d.app.ssh.activeSession()
	rawSess.status = sshConnected
	if !d.sshStartRecording(rawSess) {
		t.Fatal("raw recorder did not start")
	}
	rawPath := rawSess.recordPath
	d.sshFeedOutputToTerminal(rawSess, []byte("\x1b[31mraw\x1b[0m\r\n"))
	d.sshStopRecording(rawSess)
	rawData, err := os.ReadFile(rawPath)
	if err != nil {
		t.Fatalf("raw log unreadable: %v", err)
	}
	if string(rawData) != "\x1b[31mraw\x1b[0m\r\n" {
		t.Fatalf("raw log=%q", string(rawData))
	}
}

func TestSSHP2SnippetTemplateParseDedupeDefaultPreview(t *testing.T) {
	if vars := sshSnippetParseTemplate("ls -la /tmp"); len(vars) != 0 {
		t.Fatalf("plain command produced vars: %+v", vars)
	}
	vars := sshSnippetParseTemplate("echo {{name}} {{name:two}} {{n:2}} {{path:/tmp}} {{name:ignored}}")
	want := []sshSnippetVar{{"name", ""}, {"n", "2"}, {"path", "/tmp"}}
	if len(vars) != len(want) {
		t.Fatalf("vars=%+v want=%+v", vars, want)
	}
	for i := range want {
		if vars[i] != want[i] {
			t.Fatalf("var[%d]=%+v want=%+v", i, vars[i], want[i])
		}
	}
	if got := sshSnippetExpandTemplate("echo {{name}} {{n:2}} {{path:/tmp}}",
		map[string]string{"name": "hi", "n": "3"}); got != "echo hi 3 /tmp" {
		t.Fatalf("expand=%q", got)
	}
	if got := sshSnippetPreviewTemplate("echo {{name:world}} {{name}} {{n:2}}"); got != "echo world world 2" {
		t.Fatalf("preview=%q", got)
	}
	if got := sshSnippetExpandTemplate("{{url:http://x}}", map[string]string{"url": "https://y"}); got != "https://y" {
		t.Fatalf("colon default expand=%q", got)
	}
	// 未识别语法/未闭合占位符保持字面量。
	literal := "{{bad-name}} {{1x}} {{}} {{unclosed {{ok}}"
	if vars := sshSnippetParseTemplate(literal); len(vars) != 1 || vars[0].Name != "ok" {
		t.Fatalf("unexpected vars for literal syntax: %+v", vars)
	}
	if got := sshSnippetExpandTemplate(literal, map[string]string{"ok": "yes"}); got != "{{bad-name}} {{1x}} {{}} {{unclosed yes" {
		t.Fatalf("literal preservation failed: %q", got)
	}
	if got := sshSnippetExpandTemplate("a {{x:}} b", map[string]string{}); got != "a  b" {
		t.Fatalf("empty default=%q", got)
	}
}

func TestSSHP2SnippetTemplatePersistAndLegacyJSON(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	d.liveDataDir = t.TempDir()
	id := sshP2SaveSnippet(t, d, "Disk", "df -h {{path:/}}", "ops", true)
	item := d.sshSnippetByID(id)
	if item == nil || item.Group != "ops" || !item.AutoEnter || item.Command != "df -h {{path:/}}" {
		t.Fatalf("saved snippet=%+v", item)
	}
	d.app.ssh.sidebar.Snippets = nil
	d.loadSSHSidebar()
	item = d.sshSnippetByID(id)
	if item == nil || item.Group != "ops" || !item.AutoEnter {
		t.Fatalf("snippet did not restore from json: %+v", item)
	}
	// 旧 ssh_sidebar.json 使用导出字段名（大写键）且没有 group/autoEnter。
	legacy := `{"Snippets":[{"ID":"legacy","Name":"Uptime","Command":"uptime"}],"History":[]}`
	if err := os.WriteFile(filepath.Join(d.liveDataDir, "ssh_sidebar.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	d.loadSSHSidebar()
	if got := d.sshSnippetByID("legacy"); got == nil || got.Name != "Uptime" || got.Command != "uptime" ||
		got.Group != "" || got.AutoEnter {
		t.Fatalf("legacy snippet not compatible: %+v", got)
	}
	// 旧调用（重命名）保留扩展字段。
	if !d.saveSSHSnippet("legacy", "Uptime2", "uptime -p") {
		t.Fatal("rename save failed")
	}
	if got := d.sshSnippetByID("legacy"); got == nil || got.Name != "Uptime2" || got.Command != "uptime -p" {
		t.Fatalf("renamed snippet=%+v", got)
	}
}

func TestSSHP2SnippetTemplateNoVarAutoEnterProdConfirm(t *testing.T) {
	sshP2ResetHooks(t)
	d, sess := sshViewportNativeWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	t.Cleanup(func() { d.closeModal(); d.closeConfirm() })
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: "hprod", name: "prod", host: "10.0.0.9", port: "22", user: "root", env: envProd})
	d.sshHostByID("h1").env = envTest
	var writes []string
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		writes = append(writes, string(data))
		return true
	}
	autoID := sshP2SaveSnippet(t, d, "Uptime", "uptime", "", true)
	plainID := sshP2SaveSnippet(t, d, "Pwd", "pwd", "", false)
	varsID := sshP2SaveSnippet(t, d, "Echo", "echo {{x:hi}}", "", false)

	// 生产环境 + AutoEnter：先确认，取消不写入。
	sess.hostID = "hprod"
	writes = nil
	d.useSSHSnippet(autoID)
	if !d.confirm.open || len(writes) != 0 {
		t.Fatalf("prod AutoEnter must confirm before writing: open=%v writes=%q", d.confirm.open, writes)
	}
	d.closeConfirm()
	if len(writes) != 0 {
		t.Fatalf("cancelled prod confirm wrote: %q", writes)
	}
	d.useSSHSnippet(autoID)
	if !d.confirm.open {
		t.Fatal("prod AutoEnter did not open confirmation")
	}
	d.confirmAccepted()
	if len(writes) != 1 || writes[0] != "uptime\r" {
		t.Fatalf("accepted prod AutoEnter writes=%q", writes)
	}
	// 测试环境 + AutoEnter：无确认直接加回车。
	sess.hostID = "h1"
	writes = nil
	d.useSSHSnippet(autoID)
	if d.confirm.open || len(writes) != 1 || writes[0] != "uptime\r" {
		t.Fatalf("test AutoEnter writes=%q confirm=%v", writes, d.confirm.open)
	}
	// 非 AutoEnter：保持原行为（不加回车，即使生产环境也不确认）。
	sess.hostID = "hprod"
	writes = nil
	d.useSSHSnippet(plainID)
	if d.confirm.open || len(writes) != 1 || writes[0] != "pwd" {
		t.Fatalf("plain snippet writes=%q confirm=%v", writes, d.confirm.open)
	}
	// 有变量：打开变量弹窗，不直接写入。
	writes = nil
	d.useSSHSnippet(varsID)
	if !d.modal.open || d.modal.kind != modalSSHSnippetVars || len(writes) != 0 {
		t.Fatalf("vars snippet modal open=%v kind=%v writes=%q", d.modal.open, d.modal.kind, writes)
	}
}

func TestSSHP2SnippetTemplateVarsModalFlow(t *testing.T) {
	sshP2ResetHooks(t)
	d, sess := sshViewportNativeWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	t.Cleanup(func() {
		d.closeModal()
		d.closeConfirm()
		d.releaseEditBrush()
		d.releaseFieldBrush()
	})
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: "hprod", name: "prod", host: "10.0.0.9", port: "22", user: "root", env: envProd})
	d.sshHostByID("h1").env = envTest
	var writes []string
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		writes = append(writes, string(data))
		return true
	}
	svID := sshP2SaveSnippet(t, d, "Deploy {{name:world}}", "echo {{name:world}} {{name}} {{n:2}}", "ops", false)
	paintModal := func() {
		buf := testOffscreenSurface(t, 800)
		d.hits.reset()
		d.paintModal(buf.dc)
	}

	d.useSSHSnippet(svID)
	if !d.modal.open || d.modal.kind != modalSSHSnippetVars || d.modal.snippetVars == nil {
		t.Fatal("vars modal did not open")
	}
	st := d.modal.snippetVars
	if len(st.vars) != 2 || st.vars[0].Name != "name" || st.vars[1].Name != "n" ||
		st.vars[0].Default != "world" || st.vars[1].Default != "2" {
		t.Fatalf("vars state=%+v", st.vars)
	}
	if len(st.edits) != 2 || st.edits[0] == 0 || st.edits[1] == 0 {
		t.Fatal("vars modal did not create one native edit per unique var")
	}
	if nativeEditText(st.edits[0]) != "world" || nativeEditText(st.edits[1]) != "2" {
		t.Fatalf("prefilled defaults=%q/%q", nativeEditText(st.edits[0]), nativeEditText(st.edits[1]))
	}
	// 用户输入 → 实时预览展开。
	// 直接用 WM_SETTEXT 写入输入框。
	setEditText := func(h uintptr, s string) {
		wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(s))))
	}
	setEditText(st.edits[0], "hi")
	setEditText(st.edits[1], "3")
	if got := d.sshSnippetVarsExpanded(); got != "echo hi hi 3" {
		t.Fatalf("live preview expansion=%q", got)
	}
	// 填充到终端：不执行（无回车），关闭后焦点回终端。
	paintModal()
	if d.modal.altRect == (wapi.RECT{}) {
		t.Fatal("fill button rect not laid out")
	}
	if !d.sshSnippetVarsClick((d.modal.altRect.Left+d.modal.altRect.Right)/2, (d.modal.altRect.Top+d.modal.altRect.Bottom)/2) {
		t.Fatal("fill click not consumed")
	}
	if d.modal.open {
		t.Fatal("fill action did not close modal")
	}
	if len(writes) != 1 || writes[0] != "echo hi hi 3" {
		t.Fatalf("fill writes=%q", writes)
	}
	if d.app.ssh.termFocus != sess.id {
		t.Fatalf("terminal focus not restored after fill: %d", d.app.ssh.termFocus)
	}

	// 测试环境直接执行：展开 + 回车，关闭弹窗。
	writes = nil
	d.useSSHSnippet(svID)
	paintModal()
	if !d.sshSnippetVarsClick((d.modal.okRect.Left+d.modal.okRect.Right)/2, (d.modal.okRect.Top+d.modal.okRect.Bottom)/2) {
		t.Fatal("execute click not consumed")
	}
	if len(writes) != 1 || writes[0] != "echo world world 2\r" {
		t.Fatalf("test execute writes=%q", writes)
	}

	// 生产环境直接执行：确认框默认取消，取消不写；确认后写入。
	sess.hostID = "hprod"
	writes = nil
	d.useSSHSnippet(svID)
	paintModal()
	d.sshSnippetVarsClick((d.modal.okRect.Left+d.modal.okRect.Right)/2, (d.modal.okRect.Top+d.modal.okRect.Bottom)/2)
	if !d.confirm.open || len(writes) != 0 {
		t.Fatalf("prod execute must confirm first: open=%v writes=%q", d.confirm.open, writes)
	}
	d.closeConfirm()
	if len(writes) != 0 {
		t.Fatalf("cancelled prod execute wrote %q", writes)
	}
	d.useSSHSnippet(svID)
	paintModal()
	d.sshSnippetVarsClick((d.modal.okRect.Left+d.modal.okRect.Right)/2, (d.modal.okRect.Top+d.modal.okRect.Bottom)/2)
	if !d.confirm.open {
		t.Fatal("prod execute confirmation missing")
	}
	d.confirmAccepted()
	if len(writes) != 1 || writes[0] != "echo world world 2\r" {
		t.Fatalf("accepted prod execute writes=%q", writes)
	}

	// 取消：关闭弹窗、不写入、焦点回终端。
	sess.hostID = "h1"
	writes = nil
	d.useSSHSnippet(svID)
	paintModal()
	if !d.sshSnippetVarsClick((d.modal.noRect.Left+d.modal.noRect.Right)/2, (d.modal.noRect.Top+d.modal.noRect.Bottom)/2) {
		t.Fatal("cancel click not consumed")
	}
	if d.modal.open || len(writes) != 0 || d.app.ssh.termFocus != sess.id {
		t.Fatalf("cancel state open=%v writes=%q focus=%d", d.modal.open, writes, d.app.ssh.termFocus)
	}
}

func TestSSHP2ZmodemUIDetectorPausesVT(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	sess := sshP2Session(t, d, "h1")
	protoCh := make(chan string, 8)
	run := func(ctx context.Context, rw io.ReadWriter) ([]string, error) {
		buf := make([]byte, 32)
		for {
			n, err := rw.Read(buf)
			if n > 0 {
				select {
				case protoCh <- string(buf[:n]):
				default:
				}
			}
			if err != nil {
				return nil, err
			}
		}
	}
	sshZmodemStartHook = func(dd *nativeWindow, ss *sshSession, dir ssh.ZmodemDirection, proto []byte) {
		if dir != ssh.ZmodemDownload {
			t.Errorf("detected direction=%v want download", dir)
		}
		if !dd.sshZmodemStartWith(ss, dir, proto, "file.bin", 100, run) {
			t.Error("fake transfer did not start")
		}
	}
	// 终端前缀 + 起始头同包到达：前缀显示，协议字节不入网格。
	d.sshFeedOutputToTerminal(sess, []byte("before **\x18B00tail"))
	if !sshZmodemTransportActive(sess) {
		t.Fatal("ZMODEM transfer not active after start signature")
	}
	row := sshTermRowText(sess, 0)
	if !strings.Contains(row, "before") {
		t.Fatalf("terminal prefix lost: %q", row)
	}
	if strings.Contains(row, "\x18") || strings.Contains(row, "B00") {
		t.Fatalf("protocol bytes entered terminal grid: %q", row)
	}
	// 传输期间新字节全部进协议队列，不再进入终端。
	d.sshFeedOutputToTerminal(sess, []byte("PROTO2"))
	if got := sshTermRowText(sess, 0); strings.Contains(got, "PROTO2") || strings.Contains(got, "\x18") {
		t.Fatalf("transfer bytes leaked into grid: %q", got)
	}
	sawProto := false
	deadline := time.After(2 * time.Second)
	for !sawProto {
		select {
		case chunk := <-protoCh:
			if strings.Contains(chunk, "PROTO2") {
				sawProto = true
			}
		case <-deadline:
			t.Fatal("protocol bytes did not reach the ZMODEM engine pipe")
		}
	}
	// 取消后恢复终端：清空弹窗状态并继续解析后续输出。
	d.sshZmodemCancel(sess)
	sshP2WaitFor(t, d, func() bool { return !sshZmodemTransportActive(sess) })
	d.sshFeedOutputToTerminal(sess, []byte("after"))
	row = sshTermRowText(sess, 0)
	if !strings.Contains(row, "after") || strings.Contains(row, "\x18") || strings.Contains(row, "B00") {
		t.Fatalf("terminal not restored after cancel: %q", row)
	}
}

func TestSSHP2ZmodemUIProgressBarGeometryHitCancel(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	sess := sshP2Session(t, d, "h1")
	started := make(chan struct{})
	run := func(ctx context.Context, rw io.ReadWriter) ([]string, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if !d.sshZmodemStartWith(sess, ssh.ZmodemDownload, []byte("head"), "report.csv", 4096, run) {
		t.Fatal("fake transfer did not start")
	}
	<-started
	area := box(0, 0, d.px(600), d.px(400))
	layout := sshZmodemBarLayoutFor(d, area)
	if blockedRect(layout.bar) || blockedRect(layout.cancel) || blockedRect(layout.track) {
		t.Fatalf("progress bar layout empty: %+v", layout)
	}
	if !insideRect(layout.bar, layout.cancel.Left, layout.cancel.Top) || !insideRect(layout.bar, layout.cancel.Right-1, layout.cancel.Bottom-1) {
		t.Fatalf("cancel button outside bar: bar=%+v cancel=%+v", layout.bar, layout.cancel)
	}
	if !insideRect(layout.bar, layout.track.Left, layout.track.Top) || layout.track.Right > layout.cancel.Left {
		t.Fatalf("track overlaps cancel/bar: track=%+v cancel=%+v", layout.track, layout.cancel)
	}
	buf := testOffscreenSurface(t, 700)
	d.hits.reset()
	d.paintSSHZmodemBar(buf.dc, area, sess, 0)
	cx, cy := (layout.cancel.Left+layout.cancel.Right)/2, (layout.cancel.Top+layout.cancel.Bottom)/2
	hit, ok := d.hits.at(cx, cy)
	if !ok || hit.action.kind != "ssh-zmodem-cancel" || hit.action.n != 0 {
		t.Fatalf("cancel hit missing: ok=%v action=%+v", ok, hit.action)
	}
	d.dispatch(hit.action)
	if !sess.zmodem.transfer.info().canceling {
		t.Fatal("cancel action did not mark transfer canceling")
	}
	sshP2WaitFor(t, d, func() bool { return !sshZmodemTransportActive(sess) })
}

func TestSSHP2ZmodemUIUploadPickerCancelAbort(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	sess := sshP2Session(t, d, "h1")
	var writes []string
	sshZmodemRawWriteHook = func(id int, data []byte) bool {
		if id != sess.id {
			t.Errorf("raw write routed to session %d want %d", id, sess.id)
		}
		writes = append(writes, string(data))
		return true
	}
	sshZmodemPickFile = func(initialDir string) (string, bool) {
		if initialDir == "" {
			t.Error("picker initial dir empty")
		}
		return "", false
	}
	// 远端 rz → 上传方向（**\x18B01）；用户取消文件选择。
	d.sshFeedOutputToTerminal(sess, []byte("**\x18B01"))
	if sshZmodemTransportActive(sess) {
		t.Fatal("cancelled upload picker must not leave transfer active")
	}
	if len(writes) != 1 || writes[0] != string(sshZmodemAbortSeq) {
		t.Fatalf("picker cancel abort sequence=%q", writes)
	}
	if row := sshTermRowText(sess, 0); strings.Contains(row, "\x18") || strings.Contains(row, "B01") {
		t.Fatalf("upload protocol bytes leaked into grid: %q", row)
	}
}

func TestSSHP2ZmodemUIDownloadPathOverwriteConfirmAudit(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	sess := sshP2Session(t, d, "h1")
	downloadDir := t.TempDir()
	d.app.settings.DownloadDir = downloadDir
	store, err := audit.Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	d.live = &liveWorkbench{records: audit.NewService(store)}
	t.Cleanup(func() { d.live = nil })

	host := d.sshHostByID("h1")
	opts := d.sshZmodemReceiveOptions(sess, context.Background(), host)
	if opts.Dir != downloadDir {
		t.Fatalf("download dir=%q want %q", opts.Dir, downloadDir)
	}
	if opts.Overwrite {
		t.Fatal("overwrite must not be pre-authorized")
	}
	existing := filepath.Join(downloadDir, "report.csv")
	if err := os.WriteFile(existing, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	var confirmed []string
	sshZmodemOverwriteConfirmHook = func(name string, fi os.FileInfo) bool {
		confirmed = append(confirmed, name)
		if fi == nil || fi.Name() != "report.csv" {
			t.Errorf("confirm got existing=%v", fi)
		}
		return false
	}
	if ok, err := opts.ConfirmOverwrite("report.csv", info); err != nil || ok {
		t.Fatalf("default cancel overwrite: ok=%v err=%v", ok, err)
	}
	sshZmodemOverwriteConfirmHook = func(name string, fi os.FileInfo) bool { return true }
	if ok, err := opts.ConfirmOverwrite("report.csv", info); err != nil || !ok {
		t.Fatalf("accepted overwrite: ok=%v err=%v", ok, err)
	}
	if len(confirmed) != 1 || confirmed[0] != "report.csv" {
		t.Fatalf("overwrite confirm calls=%v", confirmed)
	}
	// 无窗口/未注入时不得默认覆盖（默认取消）。
	sshZmodemOverwriteConfirmHook = nil
	headless := sshP2Window(t, sshP2Hosts())
	if ok, err := headless.sshZmodemConfirmOverwrite(context.Background(), "report.csv", info); ok || err != nil {
		t.Fatalf("headless overwrite must default cancel: ok=%v err=%v", ok, err)
	}
	// 每个文件终态通过 Audit 回调写入审计。
	now := time.Now()
	opts.Audit(ssh.ZmodemAuditRecord{Direction: ssh.ZmodemDownload, FileName: "report.csv",
		Bytes: 321, State: ssh.ZmodemStateCompleted, StartedAt: now, FinishedAt: now.Add(time.Second)})
	opts.Audit(ssh.ZmodemAuditRecord{Direction: ssh.ZmodemUpload, FileName: "bad.txt",
		Bytes: 7, State: ssh.ZmodemStateFailed, Err: errors.New("boom"), StartedAt: now, FinishedAt: now})
	recs, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	downloadOK, uploadOK := false, false
	for _, rec := range recs {
		if rec.Module != audit.ModuleSFTP || rec.Target != auditSSHTarget(*host) {
			continue
		}
		if rec.Action == "zmodem-download" && rec.State == "succeeded" && rec.Counts["bytes"] == 321 &&
			rec.Environment == core.EnvTesting && strings.Contains(rec.Message, "report.csv") {
			downloadOK = true
		}
		if rec.Action == "zmodem-upload" && rec.State == "failed" && strings.Contains(rec.Message, "bad.txt") {
			uploadOK = true
		}
	}
	if !downloadOK || !uploadOK {
		t.Fatalf("ZMODEM audit records missing: %+v", recs)
	}
}

func TestSSHP2ZmodemUIRestoreTerminalAfterFinishCancel(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	sess := sshP2Session(t, d, "h1")
	// 传输中：远端字节不进终端，键盘输入被阻止。
	run := func(ctx context.Context, rw io.ReadWriter) ([]string, error) {
		buf := make([]byte, 8)
		for {
			if _, err := rw.Read(buf); err != nil {
				return nil, err
			}
		}
	}
	if !d.sshZmodemStartWith(sess, ssh.ZmodemDownload, []byte("**\x18B00"), "a.bin", 10, run) {
		t.Fatal("fake transfer did not start")
	}
	d.sshFeedOutputToTerminal(sess, []byte("during"))
	if got := sshTermRowText(sess, 0); strings.Contains(got, "during") {
		t.Fatalf("bytes entered terminal during transfer: %q", got)
	}
	var typed []string
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		typed = append(typed, string(data))
		return true
	}
	if d.sshWriteToSession(sess, []byte("x")) || len(typed) != 0 {
		t.Fatal("terminal input was not suspended during transfer")
	}
	// 取消 → 引擎返回 → 终端输出与输入恢复。
	d.sshZmodemCancel(sess)
	sshP2WaitFor(t, d, func() bool { return !sshZmodemTransportActive(sess) })
	d.sshFeedOutputToTerminal(sess, []byte("restored"))
	if got := sshTermRowText(sess, 0); !strings.Contains(got, "restored") {
		t.Fatalf("terminal output not restored after cancel: %q", got)
	}
	if !d.sshWriteToSession(sess, []byte("y")) || len(typed) != 1 || typed[0] != "y" {
		t.Fatalf("terminal input not restored after cancel: %v", typed)
	}
	// 正常完成 → 同样恢复。
	doneRun := func(ctx context.Context, rw io.ReadWriter) ([]string, error) {
		return []string{"ok.bin"}, nil
	}
	if !d.sshZmodemStartWith(sess, ssh.ZmodemDownload, []byte("h"), "ok.bin", 1, doneRun) {
		t.Fatal("second fake transfer did not start")
	}
	sshP2WaitFor(t, d, func() bool { return !sshZmodemTransportActive(sess) })
	d.sshFeedOutputToTerminal(sess, []byte(" after-finish"))
	if got := sshTermRowText(sess, 0); !strings.Contains(got, "after-finish") {
		t.Fatalf("terminal output not restored after finish: %q", got)
	}
}
