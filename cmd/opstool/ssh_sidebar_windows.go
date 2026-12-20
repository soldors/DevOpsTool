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
	ID        string `json:"id"`
	Name      string `json:"name"`
	Command   string `json:"command"`
	Group     string `json:"group,omitempty"`
	AutoEnter bool   `json:"autoEnter,omitempty"`
}

type sshRecentHost struct {
	HostID, Name, Address string
	ConnectedAt           time.Time
}

type sshSidebarData struct {
	Snippets        []sshSnippet
	History         []sshRecentHost
	HostGroups      []string `json:",omitempty"`
	CollapsedGroups []string
}

type sshSidebarState struct {
	sshSidebarData
	tab        int
	filters    [3]string
	newAnchor  wapi.RECT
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
			d.setToast("无法保存 SSH 侧栏配置")
			return false
		}
	}
	s.sshSidebarData = next
	d.invalidate()
	return true
}

func (d *nativeWindow) sshConnectionReady(sess *sshSession, host sshHost) {
	if old := sess.connectedHost; old.id != "" && (old.host != host.host || old.port != host.port || old.user != host.user || old.JumpHostID != host.JumpHostID) {
		sess.sftpPath = "."
		sess.sftpEntries, sess.sftpPrevEntries = nil, nil
		sess.sftpHasPrev = false
		sess.sftpSelected, sess.sftpShownFrom, sess.sftpPrevPath = "", "", ""
		sess.sftpScroll = 0
	}
	sess.connectedHost = host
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
	// P2-4：设置开启时，新连接会话自动开始录制（幂等）。
	d.sshAutoStartRecording(sess)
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
	d.openSSHSnippetModal(id)
}

func (d *nativeWindow) saveSSHSnippet(id, name, command string) bool {
	// 兼容旧调用：保留编辑中片段的已有分组与自动回车设置。
	if existing := d.sshSnippetByID(id); existing != nil {
		return d.saveSSHSnippetFull(id, name, command, existing.Group, existing.AutoEnter)
	}
	return d.saveSSHSnippetFull(id, name, command, "", false)
}

func (d *nativeWindow) saveSSHSnippetFull(id, name, command, group string, autoEnter bool) bool {
	next := d.app.ssh.sidebar.sshSidebarData
	next.Snippets = slices.Clone(next.Snippets)
	name = strings.TrimSpace(name)
	command = strings.ReplaceAll(command, "\r\n", "\n")
	group = strings.TrimSpace(group)
	if name == "" || strings.TrimSpace(command) == "" {
		return false
	}
	if id == "" {
		base := time.Now().UnixNano()
		id = strconv.FormatInt(base, 36)
		for exists := true; exists; {
			exists = false
			for _, v := range next.Snippets {
				if v.ID == id {
					exists = true
					base++
					id = strconv.FormatInt(base, 36)
					break
				}
			}
		}
		next.Snippets = append(next.Snippets, sshSnippet{ID: id, Name: name, Command: command, Group: group, AutoEnter: autoEnter})
	} else {
		idx := slices.IndexFunc(next.Snippets, func(v sshSnippet) bool { return v.ID == id })
		if idx < 0 {
			return false
		}
		next.Snippets[idx] = sshSnippet{ID: id, Name: name, Command: command, Group: group, AutoEnter: autoEnter}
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
	d.useSSHSnippetTemplate(item)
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
