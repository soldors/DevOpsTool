package main

// ssh_sftp_actions_windows.go · P1-3 SFTP 抽屉交互：右键菜单、远端管理操作、
// 跟随终端目录（OSC 7 驱动、防抖、代次校验）与编辑器 I/O 接线。

import (
	"context"
	"fmt"
	"os"
	"path"

	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/soldors/winui/host"
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
)

// sftpFollowDelay 是终端目录变化到 SFTP 刷新之间的防抖窗口。
var sftpFollowDelay = 200 * time.Millisecond

// sftpManageTimeout 限制单次远端管理/读写操作，避免断网时永久占用。
const sftpManageTimeout = 30 * time.Second

// sftpUploadPicker 用于测试替换原生文件选择器。
var sftpUploadPicker = func(d *nativeWindow) []string {
	paths, err := pickOpenFiles(d.hwnd, host.FileDialog{Title: "选择要上传的文件", Directory: d.settingsDownloadDir(), Filters: allFilesFilter()})
	if err != nil {
		d.setToast("选择上传文件失败：" + err.Error())
	} else if len(paths) == 0 {
		d.setToast("已取消上传")
	}
	return paths
}

// ---------- 路径与展示辅助 ----------

// sftpJoinPath 把远端目录与名称拼接，保留 "." 相对根与 "/" 绝对根语义。
func sftpJoinPath(dir, name string) string {
	if name == "" {
		return dir
	}
	if dir == "" || dir == "." {
		if dir == "." {
			return "./" + name
		}
		return name
	}
	dir = strings.TrimRight(dir, "/")
	if dir == "" {
		return "/" + name
	}
	return dir + "/" + name
}

func sftpBaseName(p string) string {
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/"
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func validSFTPEntryName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return fmt.Errorf("名称无效：不能为空、包含路径分隔符或为 . / ..")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("名称不能包含控制字符")
		}
	}
	return nil
}

// sftpModeText 返回四位八进制权限（如 0644）。
func sftpModeText(mode uint32) string {
	if mode == 0 {
		return ""
	}
	return fmt.Sprintf("%04o", mode&0o7777)
}

// sftpModTimeText 返回短时间戳（月-日 时:分）。
func sftpModTimeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("01-02 15:04")
}

// sftpEntryMetaText 组合权限与修改时间。
func sftpEntryMetaText(e sftpEntry) string {
	parts := make([]string, 0, 2)
	if m := sftpModeText(e.mode); m != "" {
		parts = append(parts, m)
	}
	if t := sftpModTimeText(e.modTime); t != "" {
		parts = append(parts, t)
	}
	return strings.Join(parts, "  ")
}

// sftpMetaVisible 在行宽足够时显示权限/修改时间，窄宽度隐藏。
func (d *nativeWindow) sftpMetaVisible(rowWidth int32) bool {
	return rowWidth >= d.px(340)
}

func sftpEntryVisible(sess *sshSession, e sftpEntry) bool {
	if sess != nil && sess.sftpFilter != "" && !strings.Contains(strings.ToLower(e.name), strings.ToLower(sess.sftpFilter)) {
		return false
	}
	if sess != nil && sess.sftpShowHidden {
		return true
	}
	return !strings.HasPrefix(e.name, ".")
}

// sftpVisibleEntryCount 统计当前过滤条件下可见的条目数。
func sftpVisibleEntryCount(sess *sshSession) int {
	if sess == nil {
		return 0
	}
	n := 0
	for _, e := range sess.sftpEntries {
		if sftpEntryVisible(sess, e) {
			n++
		}
	}
	return n
}

func (sess *sshSession) sftpEntryByName(name string) *sftpEntry {
	if sess == nil {
		return nil
	}
	for i := range sess.sftpEntries {
		if sess.sftpEntries[i].name == name {
			return &sess.sftpEntries[i]
		}
	}
	return nil
}

// sftpSameDir 报告 path 是否仍指向当前列出的目录。列表路径会被服务器解析的
// 真实路径回填（如 "." → "/root"），在途动作据此判定目录未被切换。
func (sess *sshSession) sftpSameDir(path string) bool {
	return sess != nil && path != "" && (sess.sftpPath == path || sess.sftpShownFrom == path)
}

// ---------- 列表导航：单击选中、双击或 Enter 进入 ----------

// sftpSelectEntry 仅把列表行标记为选中，不改变目录。
func (d *nativeWindow) sftpSelectEntry(sess *sshSession, name string) {
	if sess == nil {
		return
	}
	sess.selectSFTP(name, ctrlDown(), shiftDown())
	d.invalidate()
}
func (s *sshSession) clearSFTPSelection() {
	s.sftpSelected = ""
	s.sftpLastSelectIdx = -1
	s.sftpSelectedSet = nil
}
func (s *sshSession) selectSFTP(name string, ctrl, shift bool) {
	rows := sftpVisibleEntries(s)
	idx := -1
	for i, e := range rows {
		if e.name == name {
			idx = i
			break
		}
	}
	if name == ".." || idx < 0 {
		s.clearSFTPSelection()
		s.sftpSelected = name
		return
	}
	if s.sftpSelectedSet == nil || !ctrl {
		s.sftpSelectedSet = map[string]bool{}
	}
	if shift && s.sftpSelected != "" && s.sftpLastSelectIdx >= 0 && s.sftpLastSelectIdx < len(rows) {
		for i := min(idx, s.sftpLastSelectIdx); i <= max(idx, s.sftpLastSelectIdx); i++ {
			if !rows[i].isParent {
				s.sftpSelectedSet[rows[i].name] = true
			}
		}
	} else {
		s.sftpLastSelectIdx = idx
		if ctrl && s.sftpSelectedSet[name] {
			delete(s.sftpSelectedSet, name)
			s.sftpSelected = ""
			for k := range s.sftpSelectedSet {
				s.sftpSelected = k
				break
			}
			return
		}
		s.sftpSelectedSet[name] = true
	}
	s.sftpSelected = name
}

// sftpOpenEntry 进入当前目录下的子目录（双击目录行、Enter 或右键「打开」）。
func (d *nativeWindow) sftpOpenEntry(sess *sshSession, name string) {
	if sess == nil || name == "" || name == "." || name == ".." || sess.sftpLoading {
		return
	}
	if sess.sftpPathEditing {
		sess.sftpPathEditing = false
		d.destroySFTPPathEdit()
	}
	sess.sftpPath = sftpJoinPath(sess.sftpPath, name)
	sess.sftpShownFrom = ""
	sess.sftpManual = true
	d.cancelSFTPFollow(sess)
	sess.sftpScroll = 0
	sess.sftpGen++
	sess.clearSFTPSelection()
	if d.sshLive != nil {
		d.refreshSFTPDir(sess)
	} else {
		sess.sftpEntries = mockDirEntries(name)
	}
	d.invalidate()
}

// sftpGoParent 返回上级目录：路径栏「上级目录」按钮、双击与 Enter「..」共用。
func (d *nativeWindow) sftpGoParent(sess *sshSession) {
	if sess == nil || !sftpHasParent(sess.sftpPath) {
		return
	}
	if sess.sftpPathEditing {
		sess.sftpPathEditing = false
		d.destroySFTPPathEdit()
	}
	sess.sftpPath = sftpParentPath(sess.sftpPath)
	sess.sftpShownFrom = ""
	sess.sftpManual = true
	d.cancelSFTPFollow(sess)
	sess.sftpScroll = 0
	sess.sftpGen++
	sess.clearSFTPSelection()
	d.refreshSFTPDir(sess)
	d.invalidate()
}

// onSFTPDoubleClick 处理列表行双击：「..」返回上级，目录行（含指向目录的
// 软链）进入，文件行仅保持选中。目录请求在途时忽略，避免连续点击穿透。
func (d *nativeWindow) onSFTPDoubleClick(x, y int32) bool {
	if d.app.module != moduleSSH {
		return false
	}
	sess := d.app.ssh.activeSession()
	if sess == nil || !sess.sftpOpen || sess.status != sshConnected {
		return false
	}
	hit, ok := d.hits.at(x, y)
	if !ok {
		return false
	}
	switch hit.action.kind {
	case "sftp-parent", "sftp-dir", "sftp-file":
	default:
		return false
	}
	if sess.sftpLoading {
		return true
	}
	switch hit.action.kind {
	case "sftp-parent":
		d.sftpGoParent(sess)
	case "sftp-dir":
		d.sftpOpenEntry(sess, hit.action.a)
	default:
		d.sftpSelectEntry(sess, hit.action.a)
	}
	return true
}

// ---------- 菜单项集合 ----------

func (d *nativeWindow) sftpFileMenuItems(name string) []explorerMenuEntry {
	return []explorerMenuEntry{
		{label: "下载", kind: "download", icon: menuIconExport},
		{label: "在线编辑", kind: "edit", icon: menuIconEdit},
		{sep: true},
		{label: "重命名…", kind: "rename", icon: menuIconEdit},
		{label: "修改权限…", kind: "chmod", icon: menuIconInfo},
		{label: "复制远端路径", kind: "copy-path", icon: menuIconCopy},
		{sep: true},
		{label: "删除文件…", kind: "delete", danger: true, icon: menuIconTrash},
	}
}

func (d *nativeWindow) sftpDirMenuItems(name string) []explorerMenuEntry {
	return []explorerMenuEntry{
		{label: "打开", kind: "open", icon: menuIconFolder},
		{label: "下载目录…", kind: "download-dir", icon: menuIconExport},
		{label: "新建子目录…", kind: "mkdir", icon: menuIconPlus},
		{sep: true},
		{label: "重命名…", kind: "rename", icon: menuIconEdit},
		{label: "修改权限…", kind: "chmod", icon: menuIconInfo},
		{label: "复制路径", kind: "copy-path", icon: menuIconCopy},
		{sep: true},
		{label: "递归删除…", kind: "delete", danger: true, icon: menuIconTrash},
	}
}

func (d *nativeWindow) sftpBlankMenuItems() []explorerMenuEntry {
	sess := d.app.ssh.activeSession()
	checked := sess != nil && sess.sftpShowHidden
	hideLabel := "显示隐藏文件"
	if checked {
		hideLabel = "隐藏隐藏文件"
	}
	return []explorerMenuEntry{
		{label: "刷新", kind: "refresh", icon: menuIconRefresh},
		{sep: true},
		{label: "上传文件夹…", kind: "upload-dir", icon: menuIconFolder},
		{label: "上传…", kind: "upload", icon: menuIconPlus},
		{label: "新建文件夹…", kind: "mkdir", icon: menuIconFolder},
		{sep: true},
		{label: hideLabel, kind: "toggle-hidden", checked: checked},
	}
}

// ---------- 右键入口 ----------

// openSFTPContextMenu 在 SFTP 抽屉内按目标（文件行/目录行/空白区）打开菜单。
func (d *nativeWindow) openSFTPContextMenu(x, y int32) bool {
	if d == nil || d.app == nil || d.app.module != moduleSSH {
		return false
	}
	if d.modal.open || d.confirm.open || d.app.ssh.prompt.open || d.app.ssh.hostForm.open || d.app.ssh.downloadsOpen {
		return false
	}
	sess := d.app.ssh.activeSession()
	if sess == nil || !sess.sftpOpen || sess.status != sshConnected {
		return false
	}
	rect := d.sshSFTPRect(d.sshTerminalRectForPanel())
	if !inside(rect, x, y) {
		return false
	}
	hit, ok := d.hits.at(x, y)
	target, name := "blank", ""
	if ok {
		switch hit.action.kind {
		case "sftp-up", "sftp-refresh", "sftp-follow", "sftp-cancel", "sftp-trans-dismiss", "ssh-sftp-resize":
			return false
		case "sftp-dir":
			target, name = "dir", hit.action.a
		case "sftp-download", "sftp-file":
			target, name = "file", hit.action.a
		}
	}
	// 预取会话与目录快照，菜单异步执行时仍作用于原会话/原目录。
	uiID, hostID, dirPath := sess.id, sess.hostID, sess.sftpPath
	title := dirPath
	var items []explorerMenuEntry
	switch target {
	case "file":
		title = sftpJoinPath(dirPath, name)
		items = d.sftpFileMenuItems(name)
	case "dir":
		title = sftpJoinPath(dirPath, name)
		items = d.sftpDirMenuItems(name)
	default:
		items = d.sftpBlankMenuItems()
	}
	gen := sess.gen
	var selected []string
	if sess.sftpSelectedSet[name] && len(sess.sftpSelectedSet) > 1 {
		for _, entry := range sftpVisibleEntries(sess) {
			if !entry.isParent && sess.sftpSelectedSet[entry.name] {
				selected = append(selected, entry.name)
			}
		}
		if n := len(selected); n > 1 {
			title = fmt.Sprintf("已选 %d 项", n)
			items = []explorerMenuEntry{{label: fmt.Sprintf("批量下载所选 (%d 项)…", n), kind: "batch-download", icon: menuIconExport}, {label: fmt.Sprintf("批量删除所选 (%d 项)…", n), kind: "batch-delete", danger: true, icon: menuIconTrash}}
		}
	}
	screen := wapi.POINT{X: x, Y: y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &screen)
	}
	d.openTitledContextMenu(title, items, screen.X, screen.Y, func(choice string) {
		cur := d.sshSessionByID(uiID)
		if cur == nil || cur.hostID != hostID || cur.gen != gen {
			return
		}
		switch choice {
		case "batch-download":
			d.pickSFTPTree(cur, dirPath, selected, false)
			return
		case "batch-delete":
			msg := fmt.Sprintf("确定删除 %s 下的 %d 项？目录将递归删除，无法恢复。\n%s", dirPath, len(selected), strings.Join(selected[:min(3, len(selected))], "、"))
			d.showConfirmWith("批量删除", msg, "删除", func() {
				if s := d.sshSessionByID(uiID); s != nil && s.gen == gen && s.hostID == hostID {
					d.runSFTPTree(s, dirPath, "", selected, "删除")
				}
			})
			return
		}
		d.handleSFTPMenuChoice(cur, dirPath, target, name, choice)
	})
	return true
}

// handleSFTPMenuChoice 执行 SFTP 右键菜单项。
func (d *nativeWindow) handleSFTPMenuChoice(sess *sshSession, dirPath, target, name, choice string) {
	if sess == nil {
		return
	}
	remote := sftpJoinPath(dirPath, name)
	if target == "blank" {
		switch choice {
		case "refresh":
			sess.sftpPath = dirPath
			sess.sftpManual = true
			d.cancelSFTPFollow(sess)
			sess.sftpGen++
			d.refreshSFTPDir(sess)
			d.setToast("已刷新目录")
			d.invalidate()
		case "upload-dir":
			d.pickSFTPTree(sess, dirPath, nil, true)
		case "upload":
			d.sftpPromptUpload(sess, dirPath)
		case "mkdir":
			d.sftpPromptMkdir(sess, dirPath)
		case "toggle-hidden":
			sess.sftpShowHidden = !sess.sftpShowHidden
			sess.clearSFTPSelection()
			d.invalidate()
		}
		return
	}
	if target == "dir" {
		switch choice {
		case "download-dir":
			d.pickSFTPTree(sess, dirPath, []string{name}, false)
			return
		case "open":
			d.sftpOpenEntry(sess, name)
			return
		case "mkdir":
			d.sftpPromptMkdir(sess, remote)
			return
		}
	}
	switch choice {
	case "download":
		if target == "file" {
			d.sftpDownloadFrom(sess, dirPath, name)
		}
	case "edit":
		d.sftpBeginEdit(sess, dirPath, name)
	case "rename":
		d.sftpPromptRename(sess, remote, name)
	case "chmod":
		entry := sess.sftpEntryByName(name)
		var mode uint32
		if entry != nil {
			mode = entry.mode
		}
		d.sftpPromptChmod(sess, remote, mode)
	case "copy-path":
		message := "已复制远端路径"
		if target == "dir" {
			message = "已复制远端路径"
		}
		d.sshCopy(remote, message)
	case "delete":
		if target == "dir" {
			d.sftpConfirmDelete(sess, remote, true)
		} else {
			d.sftpConfirmDelete(sess, remote, false)
		}
	}
}

// sftpDownloadFrom 按指定目录启动下载；下载入口只服务当前活动会话。
func (d *nativeWindow) sftpDownloadFrom(sess *sshSession, dirPath, name string) {
	if sess == nil {
		return
	}
	active := d.app.ssh.activeSession()
	if active != sess {
		d.setToast("请先切换到对应会话再下载")
		d.invalidate()
		return
	}
	saved := sess.sftpPath
	sess.sftpPath = dirPath
	d.startDownload(name)
	sess.sftpPath = saved
}

// ---------- 目录/文件操作 ----------

// runSFTPManage 在后台执行远端管理操作；结束后回到 UI 线程刷新当前目录。
func (d *nativeWindow) runSFTPManage(sess *sshSession, host *sshHost, failPrefix string, fn func(context.Context, *ssh.SFTPClient) error) {
	if d == nil || sess == nil || host == nil || d.sshLive == nil {
		return
	}
	b := d.sshLive
	uiID, gen, sftpGen := sess.id, sess.gen, sess.sftpGen
	hostSnap := *host
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		parent := b.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, sftpManageTimeout)
		defer cancel()
		err := b.withSFTP(ctx, &hostSnap, fn)
		d.postToUI(func() {
			cur := d.sshSessionByID(uiID)
			if cur == nil || cur.gen != gen || cur.sftpGen != sftpGen {
				return
			}
			if err != nil {
				d.setToast(failPrefix + sshErrText(err))
				d.invalidate()
				return
			}
			cur.sftpGen++
			d.refreshSFTPDir(cur)
			d.invalidate()
		})
	}()
}

func (d *nativeWindow) sftpLiveReady(sess *sshSession, action string) (*sshHost, bool) {
	if sess == nil || d.sshLive == nil || sess.status != sshConnected {
		d.setToast("请先连接主机再" + action)
		d.invalidate()
		return nil, false
	}
	host := d.sshHostByID(sess.hostID)
	if host == nil {
		d.setToast("主机不存在或已删除")
		d.invalidate()
		return nil, false
	}
	if !d.sshTargetCurrent(sess) {
		d.setToast("主机配置已变更，请重新连接后再操作文件")
		d.invalidate()
		return nil, false
	}
	return host, true
}

func (d *nativeWindow) sftpPromptMkdir(sess *sshSession, dirPath string) {
	if sess == nil {
		return
	}
	sess.sftpPathEditing = true
	d.showModalValidated(modalInput, "新建文件夹", "远端目录："+dirPath, "", "", false, "", "", "创建",
		func(v string) string {
			if err := validSFTPEntryName(v); err != nil {
				return err.Error()
			}
			if sess.sftpEntryByName(strings.TrimSpace(v)) != nil {
				return "同名文件或目录已存在"
			}
			return ""
		}, func(text string, _ bool) {
			sess.sftpPathEditing = false
			d.sftpMakeDir(sess, dirPath, strings.TrimSpace(text))
		})
	if !d.modal.open {
		sess.sftpPathEditing = false
	}
}

func (d *nativeWindow) sftpMakeDir(sess *sshSession, dirPath, name string) {
	if sess == nil {
		return
	}
	if err := validSFTPEntryName(name); err != nil {
		d.setToast(err.Error())
		d.invalidate()
		return
	}
	remote := sftpJoinPath(dirPath, name)
	if d.sshLive == nil {
		if sess.sftpEntryByName(name) == nil {
			sess.sftpEntries = append(sess.sftpEntries, sftpEntry{name: name, isDir: true, mode: 0o755, modTime: time.Now()})
		}
		sess.sftpGen++
		d.setToast("已新建文件夹 " + remote)
		d.invalidate()
		return
	}
	host, ok := d.sftpLiveReady(sess, "新建文件夹")
	if !ok {
		return
	}
	sess.sftpGen++
	d.runSFTPManage(sess, host, "新建文件夹失败：", func(ctx context.Context, sc *ssh.SFTPClient) error {
		return sc.Mkdir(ctx, remote)
	})
}

func (d *nativeWindow) sftpPromptRename(sess *sshSession, remote, oldName string) {
	if sess == nil {
		return
	}
	sess.sftpPathEditing = true
	d.showModalValidated(modalInput, "重命名", remote, oldName, "", false, "", "", "重命名",
		func(v string) string {
			v = strings.TrimSpace(v)
			if err := validSFTPEntryName(v); err != nil {
				return err.Error()
			}
			if v == oldName {
				return "名称未变化"
			}
			if sess.sftpEntryByName(v) != nil {
				return "同名文件或目录已存在"
			}
			return ""
		}, func(text string, _ bool) {
			sess.sftpPathEditing = false
			d.sftpRenameEntry(sess, remote, strings.TrimSpace(text))
		})
	if !d.modal.open {
		sess.sftpPathEditing = false
	}
}

func (d *nativeWindow) sftpRenameEntry(sess *sshSession, oldRemote, newName string) {
	if sess == nil {
		return
	}
	if err := validSFTPEntryName(newName); err != nil {
		d.setToast(err.Error())
		d.invalidate()
		return
	}
	oldName := sftpBaseName(oldRemote)
	newRemote := sftpJoinPath(path.Dir(oldRemote), newName)
	if oldRemote == "/" || oldRemote == "." {
		d.setToast("不能重命名根目录")
		d.invalidate()
		return
	}
	if d.sshLive == nil {
		if e := sess.sftpEntryByName(oldName); e != nil {
			e.name = newName
			sess.sftpGen++
			d.setToast("已重命名为 " + newName)
		}
		d.invalidate()
		return
	}
	host, ok := d.sftpLiveReady(sess, "重命名")
	if !ok {
		return
	}
	sess.sftpGen++
	d.runSFTPManage(sess, host, "重命名失败：", func(ctx context.Context, sc *ssh.SFTPClient) error {
		return sc.Rename(ctx, oldRemote, newRemote)
	})
}

func (d *nativeWindow) sftpPromptChmod(sess *sshSession, remote string, current uint32) {
	if sess == nil {
		return
	}
	sess.sftpPathEditing = true
	value := "0644"
	if current != 0 {
		value = fmt.Sprintf("%04o", current&0o7777)
	}
	d.showModalValidated(modalInput, "修改权限", remote+"（八进制，如 0644）", value, "", false, "", "", "应用",
		func(v string) string {
			v = strings.TrimSpace(v)
			if v == "" {
				return "请输入权限位"
			}
			n, err := strconv.ParseUint(v, 8, 32)
			if err != nil || n > 0o7777 {
				return "权限无效：请输入 0000–7777 的八进制数"
			}
			return ""
		}, func(text string, _ bool) {
			sess.sftpPathEditing = false
			n, err := strconv.ParseUint(strings.TrimSpace(text), 8, 32)
			if err != nil {
				d.setToast("权限无效")
				d.invalidate()
				return
			}
			d.sftpChmodEntry(sess, remote, uint32(n))
		})
	if !d.modal.open {
		sess.sftpPathEditing = false
	}
}

func (d *nativeWindow) sftpChmodEntry(sess *sshSession, remote string, mode uint32) {
	if sess == nil {
		return
	}
	name := sftpBaseName(remote)
	if d.sshLive == nil {
		if e := sess.sftpEntryByName(name); e != nil {
			e.mode = mode & 0o7777
			sess.sftpGen++
			d.setToast("已修改权限 " + sftpModeText(mode))
		}
		d.invalidate()
		return
	}
	host, ok := d.sftpLiveReady(sess, "修改权限")
	if !ok {
		return
	}
	sess.sftpGen++
	d.runSFTPManage(sess, host, "修改权限失败：", func(ctx context.Context, sc *ssh.SFTPClient) error {
		return sc.Chmod(ctx, remote, os.FileMode(mode&0o7777))
	})
}

// sftpConfirmDelete 删除确认：始终显示完整远端路径，默认按钮为取消。
func (d *nativeWindow) sftpConfirmDelete(sess *sshSession, remote string, recursive bool) {
	if sess == nil {
		return
	}
	if remote == "/" || remote == "." || strings.TrimSpace(remote) == "" {
		d.setToast("拒绝删除根目录")
		d.invalidate()
		return
	}
	title, message, okLabel := "删除文件", "确定删除远端文件：\n"+remote+"\n删除后无法恢复。", "删除"
	if recursive {
		title = "递归删除目录"
		message = "确定递归删除远端目录及其全部内容：\n" + remote + "\n该操作不可恢复。"
		okLabel = "递归删除"
	}
	d.showConfirmWith(title, message, okLabel, func() {
		d.sftpDeleteConfirmed(sess, remote, recursive)
	})
}

func (d *nativeWindow) sftpDeleteConfirmed(sess *sshSession, remote string, recursive bool) {
	if sess == nil {
		return
	}
	name := sftpBaseName(remote)
	if d.sshLive == nil {
		for i := range sess.sftpEntries {
			if sess.sftpEntries[i].name == name {
				sess.sftpEntries = append(sess.sftpEntries[:i], sess.sftpEntries[i+1:]...)
				break
			}
		}
		sess.sftpGen++
		d.setToast("已删除 " + remote)
		d.invalidate()
		return
	}
	host, ok := d.sftpLiveReady(sess, "删除")
	if !ok {
		return
	}
	sess.sftpGen++
	d.runSFTPManage(sess, host, "删除失败：", func(ctx context.Context, sc *ssh.SFTPClient) error {
		return sc.Remove(ctx, remote, recursive)
	})
}

func (d *nativeWindow) sftpPromptUpload(sess *sshSession, dirPath string) {
	if sess == nil {
		return
	}
	if d.sshLive != nil {
		if _, ok := d.sftpLiveReady(sess, "上传"); !ok {
			return
		}
	}
	files := sftpUploadPicker(d)
	if len(files) > 0 && sess.sftpSameDir(dirPath) && d.startSFTPUpload(sess, files[0], false) {
		sess.sftpTrans.remaining = files[1:]
	}
}

// ---------- 跟随终端目录 ----------

// cancelSFTPFollow 停止待触发的跟随计时器并作废旧回调。
func (d *nativeWindow) cancelSFTPFollow(sess *sshSession) {
	if sess == nil {
		return
	}
	sess.sftpFollowSeq++
	if sess.sftpFollowTimer != nil {
		sess.sftpFollowTimer.Stop()
		sess.sftpFollowTimer = nil
	}
}

func sftpFollowAllowed(d *nativeWindow, sess *sshSession) bool {
	if d == nil || sess == nil {
		return false
	}
	if sess.sftpPathEditing {
		return false
	}
	if d.modal.open || d.confirm.open {
		return false
	}
	return sess.sftpOpen && sess.sftpFollow && !sess.sftpManual && sess.status == sshConnected &&
		sess.termCWD != "" && sess.termCWD != sess.sftpPath
}

// scheduleSFTPFollow 在终端 OSC 7 目录变化后防抖触发 SFTP 目录刷新。
func (d *nativeWindow) scheduleSFTPFollow(sess *sshSession) {
	if sess == nil {
		return
	}
	d.cancelSFTPFollow(sess)
	if !sftpFollowAllowed(d, sess) {
		return
	}
	uiID, gen, sftpGen := sess.id, sess.gen, sess.sftpGen
	target := sess.termCWD
	seq := sess.sftpFollowSeq
	sess.sftpFollowTimer = time.AfterFunc(sftpFollowDelay, func() {
		d.postToUI(func() {
			d.applySFTPFollow(uiID, gen, sftpGen, seq, target)
		})
	})
}

// applySFTPFollow 在 UI 线程复核 会话/连接代次/目录代次/防抖代次 后再刷新。
func (d *nativeWindow) applySFTPFollow(uiID, gen, sftpGen, seq int, target string) {
	cur := d.sshSessionByID(uiID)
	if cur == nil || cur.gen != gen || cur.sftpGen != sftpGen || cur.sftpFollowSeq != seq {
		return
	}
	if !sftpFollowAllowed(d, cur) || cur.termCWD != target {
		return
	}
	cur.sftpPath = target
	cur.sftpShownFrom = ""
	cur.sftpGen++
	d.refreshSFTPDir(cur)
	d.invalidate()
}

// sftpFollowNow 在用户开启跟随时立即同步到终端目录，返回是否发生了跳转。
// 终端尚未上报目录（Shell 不支持 OSC 7）时不跳转，由调用方如实提示。
func (d *nativeWindow) sftpFollowNow(sess *sshSession) bool {
	if !sftpFollowAllowed(d, sess) || sess.termCWD == sess.sftpPath {
		return false
	}
	sess.sftpPath = sess.termCWD
	sess.sftpShownFrom = ""
	sess.sftpGen++
	d.refreshSFTPDir(sess)
	return true
}

// onTerminalCWDChanged 由终端输出路径调用：仅当 OSC 7 目录实际变化时重新跟随。
func (d *nativeWindow) onTerminalCWDChanged(sess *sshSession, before string) {
	if sess == nil || before == sess.termCWD {
		return
	}
	sess.sftpManual = false
	d.scheduleSFTPFollow(sess)
}

// ---------- sshLive 远端管理接线 ----------

// withSFTP 建立一次性 SFTP 连接并执行 fn；ctx 取消时关闭连接以解除阻塞。
func (b *sshLive) withSFTP(ctx context.Context, host *sshHost, fn func(context.Context, *ssh.SFTPClient) error) error {
	if b == nil || host == nil {
		return core.NewError(core.ErrState, "sftp.open", "主机不存在", nil)
	}
	if b.creds == nil || b.client == nil {
		return core.NewError(core.ErrState, "sftp.open", "SFTP 服务不可用", nil)
	}
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	ctx, secrets, err := b.transferAuth(ctx, *host)
	if err != nil {
		return err
	}
	sc, err := b.client.OpenSFTP(ctx, target, secrets)
	if err != nil {
		return err
	}
	defer sc.Close()
	// Allow cooperative cancellation to unlink a pending upload before interrupting blocked I/O.
	done := make(chan struct{})
	defer close(done)
	stop := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			sc.Close()
		}
	})
	defer stop()
	sc.SetAuditHook(b.sftpManageAudit(*host))
	return fn(ctx, sc)
}

// sftpManageAudit 把远端写操作接到会话审计（不含秘密）。
func (b *sshLive) sftpManageAudit(host sshHost) ssh.SFTPAuditHook {
	return func(op, p string, err error) {
		if b == nil || b.audit == nil {
			return
		}
		now := time.Now()
		rec := auditRecordForSFTPManage(host, op, p, now, err)
		b.record(rec)
	}
}

func auditRecordForSFTPManage(host sshHost, op, p string, at time.Time, err error) audit.Record {
	state := "succeeded"
	message := ""
	kind := core.ErrorKind("")
	if err != nil {
		state = "failed"
		message = sshErrText(err)
		if ce, ok := err.(*core.Error); ok {
			kind = ce.Kind
		}
	}
	target := auditSSHTarget(host)
	if p != "" {
		target += "/" + strings.TrimLeft(p, "/")
	}
	return audit.Record{
		Version: 1, ID: core.NewID("audit"), Module: audit.ModuleSFTP, Action: "sftp-" + op,
		RefID: core.NewID("sftpop"), AssetID: core.AssetID(host.id), Environment: auditSSHEnv(host),
		Target: target, Source: "local", State: state, ErrorKind: kind, Message: message,
		StartedAt: at, FinishedAt: at,
	}
}

// sftpReadSmall 读取远端小文本文件（编辑器打开路径）。
func (b *sshLive) sftpReadSmall(ctx context.Context, host *sshHost, remote string) ([]byte, time.Time, os.FileMode, error) {
	var data []byte
	var mod time.Time
	var mode os.FileMode
	err := b.withSFTP(ctx, host, func(ctx context.Context, sc *ssh.SFTPClient) error {
		var rerr error
		data, mod, mode, rerr = sc.ReadSmallFile(ctx, remote, ssh.SFTPMaxSmallFileBytes)
		return rerr
	})
	return data, mod, mode, err
}

// sftpWriteSmall 写回远端小文件并返回写后 stat；冲突返回 ssh.ErrSFTPConflict。
func (b *sshLive) sftpWriteSmall(ctx context.Context, host *sshHost, remote string, data []byte,
	origMode os.FileMode, expectedMod time.Time, force bool, baseline [32]byte) (time.Time, os.FileMode, error) {
	var newMod time.Time
	var newMode os.FileMode
	err := b.withSFTP(ctx, host, func(ctx context.Context, sc *ssh.SFTPClient) error {
		if werr := sc.WriteSmallFile(ctx, remote, data, origMode, expectedMod, force, baseline); werr != nil {
			return werr
		}
		if mod, mode, serr := sc.StatFile(ctx, remote); serr == nil {
			newMod, newMode = mod, mode
		}
		return nil
	})
	return newMod, newMode, err
}
