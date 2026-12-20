package main

// ssh_host_groups_windows.go · 主机分组（折叠、搜索自动展开、重命名、按组新建）。
//
// 分组是主机记录上的自由文本（空串 = 未分组），折叠状态保存在 ssh_sidebar.json
// 的 sshSidebarData.CollapsedGroups 中；HostGroups 保留空分组，旧工作区仍可从主机推导分组。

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
	Flat      bool   // 无自定义分组时省略标题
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
	names := s.sshGroupNames()
	if len(names) == 0 && len(groups) == 1 {
		groups[0].Flat = true
		groups[0].Collapsed = false
	}
	if !searching {
		for _, name := range names {
			if _, ok := index[name]; !ok {
				groups = append(groups, sshHostGroup{Name: name, Label: name, Collapsed: s.sshGroupCollapsed(name)})
			}
		}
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
		if !g.Flat {
			top += sshGroupRowH
		}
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

func (s *sshState) sshGroupNames() []string {
	var names []string
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	for _, h := range s.hosts {
		add(h.Group)
	}
	for _, name := range s.sidebar.HostGroups {
		add(name)
	}
	return names
}

// 先保存目录，再提交有成员变化的主机列表。主机写入失败时回滚目录。
func (d *nativeWindow) saveSSHGroupChange(next sshSidebarData, hosts []sshHost) bool {
	s := &d.app.ssh
	prev := s.sidebar.sshSidebarData
	if hosts != nil && d.sshHostsErr != nil {
		d.setToast("主机配置不可用，未更改分组")
		return false
	}
	if !d.updateSSHSidebar(next) {
		return false
	}
	if hosts != nil {
		if err := d.saveSSHHostList(hosts); err != nil {
			if !d.updateSSHSidebar(prev) {
				d.setToast("主机保存失败，分组目录回滚失败，请刷新检查")
			} else {
				d.setToast("主机保存失败，未更改分组")
			}
			return false
		}
		s.hosts = hosts
		if d.sshLive != nil {
			d.sshLive.refreshHosts()
		}
	}
	d.invalidate()
	return true
}

func (d *nativeWindow) sshRenameGroup(oldName, newName string) bool {
	if strings.TrimSpace(oldName) == "" || strings.TrimSpace(newName) == "" {
		return false
	}
	return d.changeSSHGroup(oldName, newName)
}

// 空旧名表示新建，空新名表示解散分组。成员通过原有主机 ID 保持关联。
func (d *nativeWindow) changeSSHGroup(oldName, newName string) bool {
	oldName, newName = strings.TrimSpace(oldName), strings.TrimSpace(newName)
	s := &d.app.ssh
	next := s.sidebar.sshSidebarData
	next.HostGroups = s.sshGroupNames()
	if oldName == "" && newName == "" || newName == "未分组" {
		return false
	}
	if oldName != "" && !slices.Contains(next.HostGroups, oldName) {
		return false
	}
	if oldName == newName {
		return true
	}
	if slices.Contains(next.HostGroups, newName) {
		return false
	}
	var hosts []sshHost
	if oldName == "" {
		next.HostGroups = append(next.HostGroups, newName)
	} else {
		i := slices.Index(next.HostGroups, oldName)
		if newName == "" {
			next.HostGroups = slices.Delete(next.HostGroups, i, i+1)
		} else {
			next.HostGroups[i] = newName
		}
		for i, h := range s.hosts {
			if strings.TrimSpace(h.Group) == oldName {
				if hosts == nil {
					hosts = slices.Clone(s.hosts)
				}
				hosts[i].Group = newName
			}
		}
	}
	next.CollapsedGroups = slices.DeleteFunc(slices.Clone(next.CollapsedGroups), func(name string) bool { return name == oldName && oldName != "" || name == newName })
	if oldName != "" && newName != "" && s.sshGroupCollapsed(oldName) {
		next.CollapsedGroups = append(next.CollapsedGroups, newName)
	}
	return d.saveSSHGroupChange(next, hosts)
}

func (d *nativeWindow) moveSSHHostToGroup(id, name string, create bool) bool {
	s := &d.app.ssh
	i := d.sshHostIndexByID(id)
	next := s.sidebar.sshSidebarData
	next.HostGroups = s.sshGroupNames()
	if create {
		if name == "" || name == "未分组" || slices.Contains(next.HostGroups, name) {
			return false
		}
		next.HostGroups = append(next.HostGroups, name)
	}
	if i < 0 || name != "" && !slices.Contains(next.HostGroups, name) {
		return false
	}
	hosts := slices.Clone(s.hosts)
	hosts[i].Group = name
	next.CollapsedGroups = slices.DeleteFunc(slices.Clone(next.CollapsedGroups), func(v string) bool { return v == name })
	if !d.saveSSHGroupChange(next, hosts) {
		return false
	}
	s.hostSel = i
	d.sshEnsureHostVisible()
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
		{label: "删除分组...", kind: "delete-group", icon: menuIconTrash, danger: true, disabled: group == ""},
	}
}

// handleSSHGroupMenu 执行分组右键菜单动作。
func (d *nativeWindow) handleSSHGroupMenu(group, choice string) {
	switch choice {
	case "new-in-group":
		d.openSSHHostFormInGroup(group)

	case "delete-group":
		if group == "" {
			return
		}
		d.showSSHDeleteConfirm("删除分组", "删除「"+group+"」？组内主机将移至未分组，保留全部主机和会话。", "删除", func() {
			if d.changeSSHGroup(group, "") {
				d.setToast("已删除分组，主机已保留")
			}
		})
	case "rename-group":
		if group != "" {
			d.showSSHGroupNameForm(group, "")
		}
	case "new-group":
		d.showSSHGroupNameForm("", "")
	}
}

func (d *nativeWindow) showSSHGroupNameForm(group, moveID string) {
	title, caption := "新建分组", "请输入分组名称"
	if group != "" {
		title, caption = "重命名分组", "分组 · "+group
	}
	if moveID != "" {
		title = "新建分组并移入"
	}
	d.showModalValidated(modalInput, title, caption, group, "", false, "", "", "保存", func(v string) string {
		name := strings.TrimSpace(v)
		if name == "" {
			return "请输入分组名称"
		}
		if name == "未分组" {
			return "未分组为系统保留名称"
		}
		if name != group && slices.Contains(d.app.ssh.sshGroupNames(), name) {
			return "分组名称已存在"
		}
		if moveID != "" {
			if !d.moveSSHHostToGroup(moveID, name, true) {
				return "无法移动主机，请检查工作区"
			}
			return ""
		}
		if !d.changeSSHGroup(group, name) {
			return "无法保存分组，请检查工作区"
		}
		if group == "" {
			if d.app.ssh.hostFilter != "" {
				d.clearSidebarFilter(sidebarFilterSSH)
			}
			d.app.ssh.hostScroll = int(d.px(sshGroupRowH))*(1+len(d.app.ssh.sidebar.HostGroups)) + int(d.px(sshHostRowH))*len(d.app.ssh.hosts)
		}
		return ""
	}, nil)
}
