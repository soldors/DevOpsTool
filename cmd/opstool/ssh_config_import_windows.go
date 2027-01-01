package main

// ssh_config_import_windows.go · 纯 Go 导入 ~/.ssh/config（只解析配置，不读取私钥内容）。
//
// 流程：默认路径 %USERPROFILE%\.ssh\config → sshcfg.ParseFile 解析 → 预览表
// （Host / HostName / User / Port / 认证 / IdentityFile / ProxyJump / 状态）→
// 与现有主机按名称或 user@host:port 去重并标记「已存在」→ 批量分组/环境 →
// 用户确认后一次性原子写回 ssh_hosts.json。
// P30 起弹窗本体（布局、控件、消息）迁至 winui_ssh_config_import_windows.go；
// 本文件保留解析、计划与落盘等共用业务实现。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core/sshcfg"
)

const (
	sshConfigHeader   = 56
	sshConfigFooter   = 60
	sshConfigRowH     = 32
	sshConfigMaxRows  = 8
	sshConfigFieldPad = 20
)

type sshConfigImportRow struct {
	entry      sshcfg.Entry
	name       string
	hostName   string
	port       string
	user       string
	authKind   string
	keyPath    string
	proxyJump  string
	jumpHostID string
	conflict   string // "" | "name" | "endpoint" | "duplicate"
	include    bool
}

type sshConfigImportState struct {
	open                            bool
	path                            string
	rows                            []sshConfigImportRow
	warnings                        []string
	skipped                         []string
	err                             string
	overwrite                       bool
	group                           string
	env                             environment
	envSet                          bool
	scroll                          int
	parsed                          bool
	parsedPath                      string
	previewImported, previewSkipped int
}

// sshConfigDefaultPath 返回 %USERPROFILE%\.ssh\config。
func sshConfigDefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".ssh", "config")
	}
	return filepath.Join(home, ".ssh", "config")
}

// sshEndpointKey 归一化 user@host:port，用于冲突检测。
func sshEndpointKey(user, host, port string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	port = strings.TrimSpace(port)
	if port == "" {
		port = "22"
	}
	return strings.ToLower(strings.TrimSpace(user)) + "@" + host + ":" + port
}

func sshConfigExistingNameIndex(hosts []sshHost, name string) int {
	for i, h := range hosts {
		if h.id == name || h.name == name {
			return i
		}
	}
	return -1
}

func sshConfigExistingEndpointIndex(hosts []sshHost, user, host, port string) int {
	key := sshEndpointKey(user, host, port)
	for i, h := range hosts {
		if sshEndpointKey(h.user, h.host, h.port) == key {
			return i
		}
	}
	return -1
}

// sshConfigJumpAlias 从 ProxyJump 值中提取主机别名（支持 user@alias:port 写法）。
func sshConfigJumpAlias(proxyJump string) string {
	s := strings.TrimSpace(proxyJump)
	if s == "" {
		return ""
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if strings.HasPrefix(s, "[") {
		if end := strings.Index(s, "]"); end > 0 {
			return s[1:end]
		}
	}
	if i := strings.LastIndex(s, ":"); i > 0 && !strings.Contains(s[i+1:], ":") {
		s = s[:i]
	}
	return s
}

func sshConfigLookupHostID(hosts []sshHost, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	for _, h := range hosts {
		if h.id == name || h.name == name {
			return h.id, true
		}
	}
	return "", false
}

// sshConfigResolveJump 把 ProxyJump 别名解析为最终主机 id（优先本次导入别名映射）。
func sshConfigResolveJump(proxyJump string, hosts []sshHost, alias map[string]string) string {
	pj := strings.TrimSpace(proxyJump)
	if pj == "" || strings.EqualFold(pj, "none") {
		return ""
	}
	lookup := func(name string) string {
		if name == "" {
			return ""
		}
		if alias != nil {
			if id, ok := alias[name]; ok {
				if _, exists := sshConfigLookupHostID(hosts, id); exists {
					return id
				}
			}
		}
		if id, ok := sshConfigLookupHostID(hosts, name); ok {
			return id
		}
		return ""
	}
	if id := lookup(pj); id != "" {
		return id
	}
	if aliasName := sshConfigJumpAlias(pj); aliasName != pj {
		return lookup(aliasName)
	}
	return ""
}

// sshConfigBuildRows 把解析结果转成预览行，并标记与现有主机/批内重复的冲突。
func (d *nativeWindow) sshConfigBuildRows(res sshcfg.ImportResult) []sshConfigImportRow {
	rows := make([]sshConfigImportRow, 0, len(res.Entries))
	seenName := map[string]bool{}
	seenEndpoint := map[string]bool{}
	for _, e := range res.Entries {
		row := sshConfigImportRow{
			entry: e, name: strings.TrimSpace(e.Host),
			hostName: strings.TrimSpace(e.HostName), port: strings.TrimSpace(e.Port),
			user: strings.TrimSpace(e.User), authKind: sshAuthPassword,
			proxyJump: strings.TrimSpace(e.ProxyJump), include: true,
		}
		if row.hostName == "" {
			row.hostName = row.name
		}
		if row.port == "" {
			row.port = "22"
		}
		if id := strings.TrimSpace(e.IdentityFile); id != "" {
			row.authKind, row.keyPath = sshAuthKey, id
		}
		endpoint := sshEndpointKey(row.user, row.hostName, row.port)
		switch {
		case seenName[row.name] || seenEndpoint[endpoint]:
			row.conflict = "duplicate"
		case sshConfigExistingNameIndex(d.app.ssh.hosts, row.name) >= 0:
			row.conflict = "name"
		case sshConfigExistingEndpointIndex(d.app.ssh.hosts, row.user, row.hostName, row.port) >= 0:
			row.conflict = "endpoint"
		}
		seenName[row.name] = true
		seenEndpoint[endpoint] = true
		rows = append(rows, row)
	}
	return rows
}

// sshConfigLoadPreview 解析配置文件并生成预览状态（不修改主机清单）。
func (d *nativeWindow) sshConfigLoadPreview(path string) bool {
	st := &d.app.ssh.configImport
	// Only carry explicit exclusions across refreshes of the same file.
	type identity struct{ name, host, port, user, key string }
	key := func(row sshConfigImportRow) identity {
		return identity{row.name, row.hostName, row.port, row.user, row.keyPath}
	}
	excluded := map[identity]bool{}
	st.path = strings.TrimSpace(path)
	if st.parsed && st.parsedPath == st.path {
		for _, row := range st.rows {
			if !row.include && row.conflict != "duplicate" {
				excluded[key(row)] = true
			}
		}
	}
	st.previewImported, st.previewSkipped = 0, 0
	st.err = ""
	st.parsed = false
	st.parsedPath = ""
	st.rows = nil
	st.warnings = nil
	st.skipped = nil
	st.scroll = 0
	if st.path == "" {
		st.err = "请选择 SSH Config 文件"
		return false
	}
	res, err := sshcfg.ParseFile(st.path)
	if err != nil {
		st.err = "无法读取配置文件：" + err.Error()
		return false
	}
	st.warnings = res.Warnings
	st.skipped = res.Skipped
	st.rows = d.sshConfigBuildRows(res)
	for i, row := range st.rows {
		if row.conflict == "duplicate" || excluded[key(row)] {
			st.rows[i].include = false
		}
	}
	st.parsed = true
	st.parsedPath = st.path
	if len(st.rows) == 0 {
		st.err = "配置文件中没有可导入的 Host"
	}
	d.sshConfigRefreshJumps()
	return true
}

// sshConfigPlanResult 是一次导入的完整计划（不落盘）。
type sshConfigPlanResult struct {
	hosts    []sshHost
	alias    map[string]string
	rowHost  map[int]int
	imported int
	skipped  int
}

// sshConfigPlan 计算导入后的最终主机清单（冲突跳过/覆盖、批内去重、跳板解析）。
func (d *nativeWindow) sshConfigPlan() sshConfigPlanResult {
	st := &d.app.ssh.configImport
	res := sshConfigPlanResult{
		hosts: append([]sshHost(nil), d.app.ssh.hosts...),
		alias: map[string]string{}, rowHost: map[int]int{},
	}
	group := strings.TrimSpace(st.group)
	for i := range st.rows {
		row := &st.rows[i]
		if !row.include {
			res.skipped++
			continue
		}
		if row.conflict == "duplicate" {
			res.skipped++
			continue
		}
		if row.conflict != "" && !st.overwrite {
			res.skipped++
			continue
		}
		target := -1
		switch row.conflict {
		case "name":
			target = sshConfigExistingNameIndex(res.hosts, row.name)
		case "endpoint":
			target = sshConfigExistingEndpointIndex(res.hosts, row.user, row.hostName, row.port)
		}
		if target >= 0 {
			old := res.hosts[target]
			next := sshHost{
				id: old.id, name: old.name, host: row.hostName, port: row.port, user: row.user,
				authKind: row.authKind, keyPath: row.keyPath, env: st.env, Group: group,
				JumpHostID: "", live: old.live,
			}
			if row.conflict == "name" {
				next.name = row.name
			}
			if old.user == row.user && sshEndpointKey(old.user, old.host, old.port) == sshEndpointKey(row.user, row.hostName, row.port) && old.authKind == row.authKind && old.keyPath == row.keyPath {
				next.credRef = old.credRef
			}
			res.hosts[target] = next
			res.alias[row.name] = old.id
			res.rowHost[i] = target
		} else {
			if sshConfigExistingNameIndex(res.hosts, row.name) >= 0 {
				res.skipped++
				continue
			}
			res.hosts = append(res.hosts, sshHost{
				id: row.name, name: row.name, host: row.hostName, port: row.port, user: row.user,
				authKind: row.authKind, keyPath: row.keyPath, env: st.env, Group: group,
				live: d.sshLive != nil || d.liveDataDir != "",
			})
			res.alias[row.name] = row.name
			res.rowHost[i] = len(res.hosts) - 1
		}
		res.imported++
	}
	for i, hi := range res.rowHost {
		if hi < 0 || hi >= len(res.hosts) {
			continue
		}
		res.hosts[hi].JumpHostID = sshConfigResolveJump(st.rows[i].proxyJump, res.hosts, res.alias)
	}
	return res
}

// sshConfigRefreshJumps 刷新预览中的 ProxyJump → JumpHostID 关联。
func (d *nativeWindow) sshConfigRefreshJumps() {
	st := &d.app.ssh.configImport
	plan := d.sshConfigPlan()
	st.previewImported, st.previewSkipped = plan.imported, plan.skipped
	for i := range st.rows {
		if _, ok := plan.rowHost[i]; !ok {
			st.rows[i].jumpHostID = ""
			continue
		}
		st.rows[i].jumpHostID = sshConfigResolveJump(st.rows[i].proxyJump, plan.hosts, plan.alias)
	}
}

// sshConfigCommitEdits 把路径/分组控件文本镜像回业务状态。
// 控件本体与打开入口见 winui_ssh_config_import_windows.go。
func (d *nativeWindow) sshConfigCommitEdits() bool {
	ui := d.modal.configUI
	if d.modal.kind != modalSSHConfigImport || ui == nil {
		return false
	}
	ui.syncFromEdits()
	return true
}

// sshConfigConfirmImport 确认导入：一次性原子写回 ssh_hosts.json，失败保留原文件。
func (d *nativeWindow) sshConfigConfirmImport() bool { return d.sshConfigApply(d.confirmAction) }
func (d *nativeWindow) sshConfigApply(confirm func(string, string, string) bool) bool {
	st := &d.app.ssh.configImport
	if !st.open {
		return false
	}
	d.sshConfigCommitEdits()
	st.err = ""
	if !st.parsed || st.parsedPath != st.path {
		if !d.sshConfigLoadPreview(st.path) {
			d.invalidateSSHConfigModal()
			return false
		}
	}
	plan := d.sshConfigPlan()
	if plan.imported == 0 {
		st.err = "没有可导入的主机（已存在项已跳过）"
		d.invalidateSSHConfigModal()
		return false
	}
	var prod []string
	for i, idx := range plan.rowHost {
		next := plan.hosts[idx]
		pj := strings.TrimSpace(st.rows[i].proxyJump)
		if pj != "" && !strings.EqualFold(pj, "none") {
			if next.JumpHostID == "" || strings.Contains(pj, ",") {
				st.err = "无法解析跳板机：" + pj
				d.invalidateSSHConfigModal()
				return false
			}
			for _, hop := range plan.hosts {
				if hop.id != next.JumpHostID {
					continue
				}
				alias := sshConfigJumpAlias(pj)
				if pj != alias && pj != hop.user+"@"+alias && pj != alias+":"+hop.port && pj != hop.user+"@"+alias+":"+hop.port {
					st.err = "跳板机用户或端口不匹配：" + pj
					d.invalidateSSHConfigModal()
					return false
				}
			}
		}
		if err := sshJumpChainValid(plan.hosts, next.id, next.JumpHostID); err != nil {
			st.err = err.Error()
			d.invalidateSSHConfigModal()
			return false
		}
		if idx < len(d.app.ssh.hosts) {
			old := d.app.ssh.hosts[idx]
			if old.env == envProd {
				prod = append(prod, old.name+" · "+sshDisplayAddress(old)+" → "+sshDisplayAddress(next)+" · "+next.env.riskLabel())
			}
		}
	}
	if len(prod) > 0 && !confirm("覆盖生产主机", "以下生产资产将被修改，地址或用户改变后需重新配置凭据。\n"+strings.Join(prod, "\n"), "确认覆盖") {
		return false
	}
	if err := d.saveSSHHostList(plan.hosts); err != nil {
		st.err = "无法保存 SSH 主机，原有配置已保留"
		d.invalidateSSHConfigModal()
		return false
	}
	d.app.ssh.hosts = plan.hosts
	if d.sshLive != nil {
		d.sshLive.refreshHosts()
	}
	if d.app.ssh.hostSel < 0 && len(plan.hosts) > 0 {
		d.app.ssh.hostSel = 0
	}
	imported, skipped := plan.imported, plan.skipped
	if d.modal.kind == modalSSHConfigImport && d.modal.open {
		d.closeModal()
	} else {
		d.app.ssh.configImport = sshConfigImportState{}
	}
	msg := fmt.Sprintf("已导入 %d 台主机", imported)
	if skipped > 0 {
		msg += fmt.Sprintf("，跳过 %d 项", skipped)
	}
	d.setToast(msg)
	d.invalidate()
	return true
}
