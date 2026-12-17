package main

// ssh_host_groups_windows.go · 主机分组（折叠、搜索自动展开、重命名、按组新建）。
//
// 分组是主机记录上的自由文本（空串 = 未分组），折叠状态保存在 ssh_sidebar.json
// 的 sshSidebarData.CollapsedGroups 中；分组本身不需要额外注册表。

import (
	"slices"
	"strings"
)

const sshGroupRowH = 28

// sshHostGroup 是主机浏览器里的一个可折叠分组。
type sshHostGroup struct {
	Name      string // 原始分组名；空串表示未分组
	Label     string // 显示名：未分组 / 分组名
	Hosts     []int  // 组内主机索引（已按过滤词筛选）
	Collapsed bool
}

// sshGroupCollapsed 报告分组是否处于折叠状态。
func (s *sshState) sshGroupCollapsed(name string) bool {
	return slices.Contains(s.sidebar.CollapsedGroups, name)
}

// sshHostGroups 按首次出现顺序返回分组；needle 非空时自动展开所有命中分组。
func (s *sshState) sshHostGroups(needle string) []sshHostGroup {
	searching := strings.TrimSpace(needle) != ""
	var groups []sshHostGroup
	index := map[string]int{}
	for _, hi := range s.sshFilteredHosts() {
		name := strings.TrimSpace(s.hosts[hi].Group)
		gi, ok := index[name]
		if !ok {
			gi = len(groups)
			index[name] = gi
			label := name
			if label == "" {
				label = "未分组"
			}
			groups = append(groups, sshHostGroup{
				Name: name, Label: label, Collapsed: !searching && s.sshGroupCollapsed(name),
			})
		}
		groups[gi].Hosts = append(groups[gi].Hosts, hi)
	}
	return groups
}

// sshVisibleHostOrder 返回当前侧栏视觉顺序下可见的主机索引（折叠分组被跳过）。
func (s *sshState) sshVisibleHostOrder() []int {
	var out []int
	for _, g := range s.sshHostGroups(s.hostFilter) {
		if g.Collapsed {
			continue
		}
		out = append(out, g.Hosts...)
	}
	return out
}

// sshHostRowOffset 返回主机在侧栏平铺行中的逻辑 y 偏移与行高；不可见时 ok=false。
func (s *sshState) sshHostRowOffset(hostIndex int) (top int, height int, ok bool) {
	top = 0
	for _, g := range s.sshHostGroups(s.hostFilter) {
		top += sshGroupRowH
		if g.Collapsed {
			continue
		}
		for _, hi := range g.Hosts {
			if hi == hostIndex {
				return top, sshHostRowH, true
			}
			top += sshHostRowH
		}
	}
	return 0, 0, false
}

// sshSetGroupCollapsed 更新内存折叠状态并尽力写回工作区；保存失败不影响本次会话。
func (d *nativeWindow) sshSetGroupCollapsed(name string, collapsed bool) {
	s := &d.app.ssh
	next := s.sidebar.sshSidebarData
	next.CollapsedGroups = slices.Clone(next.CollapsedGroups)
	next.CollapsedGroups = slices.DeleteFunc(next.CollapsedGroups, func(v string) bool { return v == name })
	if collapsed {
		next.CollapsedGroups = append(next.CollapsedGroups, name)
	}
	if !d.updateSSHSidebar(next) {
		s.sidebar.sshSidebarData = next
		d.invalidate()
	}
}

// sshToggleGroup 折叠/展开分组（搜索态下视觉仍自动展开）。
func (d *nativeWindow) sshToggleGroup(name string) {
	d.sshSetGroupCollapsed(name, !d.app.ssh.sshGroupCollapsed(name))
}

// sshRenameGroup 重命名分组：更新全部成员主机并原子落盘。
func (d *nativeWindow) sshRenameGroup(oldName, newName string) bool {
	oldName, newName = strings.TrimSpace(oldName), strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return false
	}
	if oldName == newName {
		return true
	}
	s := &d.app.ssh
	next := slices.Clone(s.hosts)
	changed := 0
	for i := range next {
		if strings.TrimSpace(next[i].Group) == oldName {
			next[i].Group = newName
			changed++
		}
	}
	if changed == 0 {
		return false
	}
	if err := d.saveSSHHostList(next); err != nil {
		d.setToast("无法保存 SSH 主机，分组未重命名")
		return false
	}
	s.hosts = next
	// 折叠状态跟随分组名迁移。
	if s.sshGroupCollapsed(oldName) {
		sidebar := s.sidebar.sshSidebarData
		sidebar.CollapsedGroups = slices.Clone(sidebar.CollapsedGroups)
		sidebar.CollapsedGroups = slices.DeleteFunc(sidebar.CollapsedGroups, func(v string) bool { return v == oldName })
		if !slices.Contains(sidebar.CollapsedGroups, newName) {
			sidebar.CollapsedGroups = append(sidebar.CollapsedGroups, newName)
		}
		if !d.updateSSHSidebar(sidebar) {
			s.sidebar.sshSidebarData = sidebar
		}
	}
	d.setToast("已重命名分组：" + newName)
	d.invalidate()
	return true
}

// sshGroupMenu 返回分组标题右键菜单（重命名 / 新建该组主机）。
func (d *nativeWindow) sshGroupMenu(group string) (string, []explorerMenuEntry) {
	label := group
	if label == "" {
		label = "未分组"
	}
	return "分组 · " + label, []explorerMenuEntry{
		{label: "重命名分组...", kind: "rename-group", icon: menuIconEdit, disabled: group == ""},
		{label: "新建该组主机...", kind: "new-in-group", icon: menuIconPlus},
	}
}

// handleSSHGroupMenu 执行分组右键菜单动作。
func (d *nativeWindow) handleSSHGroupMenu(group, choice string) {
	switch choice {
	case "new-in-group":
		d.openSSHHostFormInGroup(group)
	case "rename-group":
		if group == "" {
			return
		}
		d.showModalValidated(modalInput, "重命名分组", "分组 · "+group, group, "", false, "", "", "保存",
			func(v string) string {
				name := strings.TrimSpace(v)
				if name == "" {
					return "请输入分组名称"
				}
				if name == group {
					return ""
				}
				if !d.sshRenameGroup(group, name) {
					return "重命名失败，请检查分组是否存在"
				}
				return ""
			}, nil)
	}
}
