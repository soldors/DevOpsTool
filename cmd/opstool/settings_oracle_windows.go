package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/soldors/winui/host"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
)

// Keep the settings snapshot comparable for dirty detection and atomic merges.
type localOraclePolicy struct {
	ShowSelf bool   `json:"showSelf,omitempty"`
	Disabled bool   `json:"disabled"`
	Mode     string `json:"mode"`
	Programs string `json:"programs"`
}

const oracleSelfName = "OpsTool.exe"

func oracleProgramName(raw string) string {
	name := filepath.Base(strings.Trim(strings.TrimSpace(raw), "\""))
	if !strings.HasSuffix(strings.ToLower(name), ".exe") || len(name) <= 4 || strings.ContainsAny(name, "*?<>|:\"\r\n") {
		return ""
	}
	if strings.EqualFold(name, oracleSelfName) {
		return oracleSelfName
	}
	return name
}

func oracleProgramList(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune("\n\r;,；，", r) }) {
		name := oracleProgramName(v)
		key := strings.ToLower(name)
		if name != "" && !seen[key] {
			seen[key] = true
			out = append(out, name)
		}
	}
	return out
}

func (p localOraclePolicy) normalized() localOraclePolicy {
	if p.Mode != "include" && p.Mode != "exclude" {
		p.Mode = "all"
	}
	p.Programs = strings.Join(oracleProgramList(p.Programs), "\n")
	return p
}

func (p localOraclePolicy) allows(name string) bool {
	if p.Disabled {
		return false
	}
	if p.Mode != "include" && p.Mode != "exclude" {
		return true
	}
	name = oracleProgramName(name)
	for rest := p.Programs; rest != ""; {
		var item string
		item, rest, _ = strings.Cut(rest, "\n")
		if strings.EqualFold(item, name) {
			return p.Mode == "include"
		}
	}
	return p.Mode == "exclude"
}

func (p localOraclePolicy) showsSelf() bool { return p.ShowSelf && p.allows(oracleSelfName) }

func (p localOraclePolicy) permitsSession(s *tracerSession) bool {
	if s.status == tracerReplay {
		return true
	}
	if s.mode == tracer.ModeLocalOracle {
		return p.allows(oracleSelfName)
	}
	if s.mode == tracer.ModeLocalOCI {
		// 用户关闭总开关或把目标程序移出白名单/加入黑名单时，立即停采并下发 CMD_STOP。
		return p.allows(s.client.name)
	}
	if isTracerNetMode(s.mode) {
		// 网络模式覆盖多个客户端进程，会话级只服从总开关；逐事件按 AppName
		// 套用同一 include/exclude 白黑名单规则（见 appendScopedTraceBatch）。
		return !p.Disabled
	}
	if s.client.pid != 0 {
		return p.allows(s.client.name)
	}
	return s.machine == nil || !p.Disabled
}

func (d *nativeWindow) applyLocalOraclePolicy(p localOraclePolicy) {
	st := &d.app.tracer
	for _, s := range st.sessions {
		if !p.permitsSession(s) && (s.status == tracerRecording || s.status == tracerStarting || s.status == tracerPaused) {
			d.tracerStop(s)
		}
	}
	if st.oci.cancel != nil {
		st.oci.cancel()
	}
	st.oci = ociInventory{generation: st.oci.generation + 1}
	if p.Disabled && st.engineFilter == "local" {
		st.engineFilter = ""
	}
	st.resetTargetSelection()
	if d.app.module == moduleTrace && st.sidebarTab == 0 && !p.Disabled {
		d.refreshOCIClients()
	}
}

func (d *nativeWindow) settingsOracleAction(id string) {
	s := &d.settingsDlg
	p := &s.working.LocalOracle
	var add string
	switch id {
	case "oracle:pick":
		path, ok := pickOpenFile(s.hwnd, host.FileDialog{Title: "选择要过滤的程序",
			Filters: []host.FileFilter{{Name: "Windows 程序 (*.exe)", Pattern: "*.exe"}}})
		if !ok {
			return
		}
		add = filepath.Base(path)
	case "oracle:paste":
		add = getClipboardText(s.hwnd)
	case "oracle:self":
		add = oracleSelfName
	default:
		if name, ok := strings.CutPrefix(id, "oracle:add:"); ok {
			add = name
			break
		}
		name, ok := strings.CutPrefix(id, "oracle:remove:")
		if !ok {
			return
		}
		var kept []string
		for _, v := range oracleProgramList(p.Programs) {
			if v != name {
				kept = append(kept, v)
			}
		}
		p.Programs = strings.Join(kept, "\n")
	}
	if id == "oracle:paste" || add != "" {
		if len(oracleProgramList(add)) == 0 {
			d.settingsModalToast("请提供 .exe 文件名，可用分号或换行分隔")
			return
		}
		p.Programs += "\n" + add
	}
	s.resetArmed = false
	d.settingsModalCommit()
}

func (d *nativeWindow) settingsOracleLayout(dc uintptr, r wapi.RECT, pal settingsPal, paint bool) int32 {
	px, p := d.px, d.settingsDlg.working.LocalOracle
	x, w, y := r.Left, r.Right-r.Left, r.Top+px(settingsHeadingH)
	gap := px(settingsItemGap)
	if paint {
		d.settingsPageHeading(dc, r, "本机 Oracle", "关闭后停止本机追踪与进程扫描，保留已有记录。", pal)
		d.settingsToggle(dc, box(x, y, w, px(settingsSwitchH)), "oraclelocal", "启用本机 Oracle 追踪", !p.Disabled, pal)
	}
	y += px(settingsSwitchH) + gap
	if paint {
		d.settingsToggle(dc, box(x, y, w, px(settingsSwitchH)), "oracleself", "显示 OpsTool 本机 SQL", p.ShowSelf, pal)
	}
	y += px(settingsSwitchH) + gap
	if paint {
		d.settingsLabel(dc, x, y, w, "程序过滤", pal)
		d.settingsSegment(dc, box(x, y+px(settingsLabelStep), w, px(settingsControlH)), "oracleprogram", []settingsOption{{"全部程序", "all"}, {"仅监控名单", "include"}, {"排除名单", "exclude"}}, p.Mode, pal)
	}
	y += d.settingsFieldStep()
	names := oracleProgramList(p.Programs)
	note := "按 .exe 名称匹配，忽略大小写。可粘贴多个名称，用分号或换行分隔。"
	if p.Mode == "include" && len(names) == 0 {
		note = "名单为空，当前不会监控任何程序。"
	}
	if paint {
		d.settingsLabel(dc, x, y, w, note, pal)
	}
	y += px(settingsLabelStep)
	buttons := []settingsOption{{"选择程序", "pick"}, {"粘贴名称", "paste"}, {"添加 OpsTool", "self"}}
	cols := 3
	if w < px(306) {
		cols = 1
	}
	bw := (w - px(6)*int32(cols-1)) / int32(cols)
	for i, b := range buttons {
		if paint {
			d.settingsPathTextButton(dc, box(x+int32(i%cols)*(bw+px(6)), y, bw, px(settingsControlH)), b.label, "oracle:"+b.value, pal)
		}
		if (i+1)%cols == 0 {
			y += px(settingsControlH) + px(6)
		}
	}
	y += gap
	if paint {
		d.settingsLabel(dc, x, y, w, "程序名单 ("+itoa(len(names))+")", pal)
	}
	y += px(settingsLabelStep)
	row := func(name, label, action string) {
		if paint && y+px(settingsControlH) > d.settingsDlg.content.Top && y < d.settingsDlg.content.Bottom {
			d.painter.textLeft(dc, box(x, y, w-px(60), px(settingsControlH)), d.painter.body, pal.text, name)
			d.settingsPathTextButton(dc, box(r.Right-px(52), y, px(52), px(settingsControlH)), label, "oracle:"+action+":"+name, pal)
		}
		y += px(settingsControlH) + gap
	}
	for _, name := range names {
		row(name, "移除", "remove")
	}
	shown := false
	for _, name := range d.settingsDlg.oracleCandidates {
		if slices.ContainsFunc(names, func(v string) bool { return strings.EqualFold(v, name) }) {
			continue
		}
		if !shown {
			if paint {
				d.settingsLabel(dc, x, y, w, "最近检测到的本机程序", pal)
			}
			y += px(settingsLabelStep)
			shown = true
		}
		row(name, "添加", "add")
	}
	return y - r.Top + px(12)
}
