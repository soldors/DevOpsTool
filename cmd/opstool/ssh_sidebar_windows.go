package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
)

const (
	sshSidebarHosts = iota
	sshSidebarSnippets
	sshSidebarHistory
)

type sshSnippet struct {
	ID, Name, Command string
}

type sshRecentHost struct {
	HostID, Name, Address string
	ConnectedAt           time.Time
}

type sshSidebarData struct {
	Snippets        []sshSnippet
	History         []sshRecentHost
	CollapsedGroups []string
}

type sshSidebarState struct {
	sshSidebarData
	tab        int
	filters    [3]string
	view       wapi.RECT
	historySel string
	err        error
}

func sshDisplayAddress(h sshHost) string {
	port := h.port
	if port == "" {
		port = "22"
	}
	return h.user + "@" + sshHostAddress(h.host, port)
}

func sshHostAddress(host, port string) string {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + port
}

func (d *nativeWindow) loadSSHSidebar() {
	if d.liveDataDir == "" {
		return
	}
	s := &d.app.ssh.sidebar
	data, err := os.ReadFile(filepath.Join(d.liveDataDir, "ssh_sidebar.json"))
	if err == nil {
		var next sshSidebarData
		err = json.Unmarshal(data, &next)
		if err == nil {
			slices.SortStableFunc(next.History, func(a, b sshRecentHost) int { return b.ConnectedAt.Compare(a.ConnectedAt) })
			s.sshSidebarData = next
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	s.err = err
	if err != nil {
		d.setToast("无法读取 SSH 片段和连接历史")
	}
}

func (d *nativeWindow) updateSSHSidebar(next sshSidebarData) bool {
	s := &d.app.ssh.sidebar
	if d.liveDataDir != "" {
		err := s.err
		if err == nil {
			err = saveSSHJSON(filepath.Join(d.liveDataDir, "ssh_sidebar.json"), next)
		}
		if err != nil {
			d.setToast("无法保存 SSH 片段和连接历史")
			return false
		}
	}
	s.sshSidebarData = next
	d.invalidate()
	return true
}

func (d *nativeWindow) sshConnectionReady(sess *sshSession, host sshHost) {
	next := d.app.ssh.sidebar.sshSidebarData
	history := make([]sshRecentHost, 0, min(len(next.History)+1, 200))
	history = append(history, sshRecentHost{host.id, host.name, sshDisplayAddress(host), time.Now()})
	for _, recent := range next.History {
		if recent.HostID != host.id && len(history) < 200 {
			history = append(history, recent)
		}
	}
	next.History = history
	d.updateSSHSidebar(next)
	if sess.sftpOpen {
		d.refreshSFTPDir(sess)
	}
	// P2-2：连接就绪后按会话开关自动启动远程监控（设置 SSHRemoteMonitor 决定新会话开关）。
	d.syncSSHRemoteMonitors()
}

func (d *nativeWindow) sshSelectSidebar(tab int) {
	s := &d.app.ssh
	if tab < sshSidebarHosts || tab > sshSidebarHistory || s.sidebar.tab == tab {
		return
	}
	s.sidebar.tab = tab
	s.hostScroll = 0
	d.syncSidebarFilterEdits()
	d.invalidate()
}

func (d *nativeWindow) sshEmptyTarget() *sshHost {
	s := &d.app.ssh
	if s.hostSel >= 0 && s.hostSel < len(s.hosts) {
		return &s.hosts[s.hostSel]
	}
	if len(s.hosts) > 0 {
		return &s.hosts[0]
	}
	return nil
}

func (d *nativeWindow) toggleSSHSidebar() {
	d.explorerCollapsed = !d.explorerCollapsed
	if d.explorerCollapsed && d.sidebarFilter.sshHwnd != 0 {
		showWindowNative.Call(d.sidebarFilter.sshHwnd, 0)
	}
	d.invalidate()
}

func (d *nativeWindow) sshSidebarKey(key uintptr, ctrl, shift, alt bool) bool {
	s := &d.app.ssh
	if d.app.module != moduleSSH || shift || alt || d.modal.open || d.confirm.open || d.settingsDlg.open ||
		s.hostForm.open || s.prompt.open || s.downloadsOpen || d.toolPopup.open {
		return false
	}
	if ctrl && key == 'B' {
		d.toggleSSHSidebar()
		return true
	}
	if d.sshTermFocused() || d.textTargetKind == "ssh-host-filter" {
		return false
	}
	if key == vkReturn && !ctrl && (d.keyboardFocus || len(s.sessions) > 0) {
		if hit, ok := d.hits.focusRect(d.focusIndex); ok {
			switch hit.action.kind {
			case "ssh-host":
				id := hit.action.a
				if !d.keyboardFocus && d.sshEmptyTarget() != nil {
					id = d.sshEmptyTarget().id
				}
				d.sshConnectOrActivate(id)
				return true
			case "ssh-history":
				d.sshOpenRecent(hit.action.a)
				return true
			case "ssh-host-open", "ssh-host-more", "ssh-host-new", "ssh-host-new-empty", "ssh-host-empty-new",
				"ssh-host-new-top", "ssh-host-filter", "ssh-host-filter-clear", "ssh-host-refresh", "ssh-sidebar-tab",
				"ssh-snippet-new", "ssh-snippet", "ssh-recent", "ssh-sess", "ssh-sess-close", "ssh-group",
				"ssh-config-import":
				d.dispatch(hit.action)
				return true
			default:
				// The existing workbench keyboard router owns toolbar and SFTP actions.
				return false
			}
		}
	}
	switch {
	case ctrl && key == 'N':
		d.openSSHHostForm()
		return true
	case !ctrl && key == vkReturn && s.sidebar.tab == sshSidebarHistory && s.sidebar.historySel != "":
		d.sshOpenRecent(s.sidebar.historySel)
		return true
	case !ctrl && key == vkReturn && (s.sidebar.tab == sshSidebarHosts || len(s.sessions) == 0):
		if host := d.sshEmptyTarget(); host != nil {
			d.sshConnectOrActivate(host.id)
			return true
		}
	}
	return false
}

func (d *nativeWindow) openSSHSnippet(id string) {
	item := d.sshSnippetByID(id)
	if id != "" && item == nil {
		return
	}
	name, command, title := "", "", "新建命令片段"
	if item != nil {
		name, command, title = item.Name, item.Command, "编辑命令片段"
	}
	d.showModalValidated(modalSSHSnippet, title, "保存常用的终端输入", name, "", false, command, "", "保存",
		func(value string) string {
			command := nativeEditText(d.modal.snippetEdit)
			if strings.TrimSpace(value) == "" || strings.TrimSpace(command) == "" {
				return "请输入片段名称和 Shell 命令"
			}
			if !d.saveSSHSnippet(id, value, command) {
				return "保存失败，请检查工作区存储"
			}
			return ""
		}, nil)
}

func (d *nativeWindow) saveSSHSnippet(id, name, command string) bool {
	next := d.app.ssh.sidebar.sshSidebarData
	next.Snippets = slices.Clone(next.Snippets)
	name = strings.TrimSpace(name)
	command = strings.ReplaceAll(command, "\r\n", "\n")
	if name == "" || strings.TrimSpace(command) == "" {
		return false
	}
	if id == "" {
		id = strconv.FormatInt(time.Now().UnixNano(), 36)
		next.Snippets = append(next.Snippets, sshSnippet{id, name, command})
	} else {
		idx := slices.IndexFunc(next.Snippets, func(v sshSnippet) bool { return v.ID == id })
		if idx < 0 {
			return false
		}
		next.Snippets[idx] = sshSnippet{id, name, command}
	}
	return d.updateSSHSidebar(next)
}

func (d *nativeWindow) sshSnippetByID(id string) *sshSnippet {
	for i := range d.app.ssh.sidebar.Snippets {
		item := &d.app.ssh.sidebar.Snippets[i]
		if item.ID == id {
			return item
		}
	}
	return nil
}

func (d *nativeWindow) removeSSHSnippet(id string) {
	next := d.app.ssh.sidebar.sshSidebarData
	next.Snippets = slices.DeleteFunc(slices.Clone(next.Snippets), func(v sshSnippet) bool { return v.ID == id })
	d.updateSSHSidebar(next)
}

func (d *nativeWindow) useSSHSnippet(id string) {
	item := d.sshSnippetByID(id)
	if item == nil {
		return
	}
	if sess := d.app.ssh.activeSession(); sess != nil && sess.status == sshConnected {
		// Send the saved text as entered, without appending Enter.
		d.sshTermFocusViewport(sess)
		d.sshWriteTermBytes([]byte(item.Command))
		return
	}
	d.sshCopy(item.Command, "已复制命令片段")
}

func (d *nativeWindow) sshCopy(text, message string) {
	if !clipboardWriter(d.hwnd, text) {
		message = "无法写入剪贴板"
	}
	d.setToast(message)
}

func (d *nativeWindow) sshOpenRecent(hostID string) {
	host := d.sshHostByID(hostID)
	if host == nil {
		d.setToast("该历史记录对应的主机已删除")
		return
	}
	for _, recent := range d.app.ssh.sidebar.History {
		if recent.HostID == hostID && recent.Address != sshDisplayAddress(*host) {
			d.setToast("主机地址已变更，请从主机列表连接")
			return
		}
	}
	d.sshOpenHostSession(hostID)
}

func sshCopyCommand(h sshHost) string {
	port := h.port
	if atoiPos(port) <= 0 {
		port = "22"
	}
	target := h.user + "@" + strings.TrimSuffix(strings.TrimPrefix(h.host, "["), "]")
	for _, ch := range target {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@._-:%", ch) {
			target = shellQuote(target)
			break
		}
	}
	if strings.HasPrefix(target, "-") {
		target = "-- " + target
	}
	return fmt.Sprintf("ssh -p %s %s", port, target)
}
