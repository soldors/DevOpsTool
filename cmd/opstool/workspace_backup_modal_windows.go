package main

// 工作区备份与迁移：设置→常规与存储 的导出入口，以及导入计划预览弹窗
// modalWorkspaceImport。安全边界完全沿用 internal/core/workspace。

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"

	"opstool/internal/core/sshcfg"
	"opstool/internal/core/workspace"
)

const settingsWorkspaceBackupDesc = "打包导出连接资产、API 集合/环境与 SSH 主机配置（不含密码与私钥明文），支持跨设备恢复。"

var workspaceConflictOptions = []struct {
	label string
	rule  workspace.ConflictRule
}{
	{"跳过冲突", workspace.ConflictSkip},
	{"覆盖已有", workspace.ConflictReplace},
	{"保留副本", workspace.ConflictKeepCopy},
}

type workspaceImportModalState struct {
	path        string
	targetDir   string
	pkg         *workspace.Package
	plan        *workspace.Plan
	creds       workspace.CredentialRefLister
	trust       workspace.TrustProbe
	rule        workspace.ConflictRule
	scroll      int32
	maxScroll   int32
	scrollbar   SlimScrollBarCore
	ruleRects   []wapi.RECT
	applyRect   wapi.RECT
	recoverRect wapi.RECT
	cancelRect  wapi.RECT
	busy        bool
	note        string
}

type workspaceImportLayout struct {
	body       wapi.RECT
	footerTop  int32
	ruleLabel  wapi.RECT
	ruleRects  []wapi.RECT
	applyRect  wapi.RECT
	cancelRect wapi.RECT
}

func (d *nativeWindow) workspaceImportLayoutFor(r wapi.RECT) workspaceImportLayout {
	px := d.px
	w := r.Right - r.Left
	footerTop := r.Bottom - px(58)
	l := workspaceImportLayout{footerTop: footerTop}
	l.ruleLabel = box(px(24), px(101), px(108), px(28))
	ruleLeft := px(132)
	ruleW := min(px(360), w-px(24)-ruleLeft)
	ruleGap := px(3)
	each := (ruleW - 2*ruleGap) / 3
	for i := 0; i < 3; i++ {
		l.ruleRects = append(l.ruleRects, box(ruleLeft+int32(i)*(each+ruleGap), px(101), each, px(28)))
	}
	l.body = box(px(24), px(140), w-px(48), footerTop-px(12)-px(140))
	l.cancelRect = box(w-px(24)-px(70), footerTop+px(13), px(70), px(32))
	l.applyRect = box(l.cancelRect.Left-px(8)-px(110), footerTop+px(13), px(110), px(32))
	return l
}

func planCounts(plan *workspace.Plan) (added, conflict, same int) {
	if plan == nil {
		return
	}
	for _, item := range plan.Items {
		switch item.Action {
		case "add":
			added++
		case "conflict":
			conflict++
		case "identical":
			same++
		}
	}
	return
}

func workspacePlanActionLabel(action string) string {
	switch action {
	case "add":
		return "新增"
	case "conflict":
		return "冲突"
	case "identical":
		return "相同"
	}
	return action
}

func workspacePlanSectionLabel(section string) string {
	switch section {
	case "assets":
		return "连接"
	case "collections":
		return "集合"
	case "environments":
		return "环境"
	case "requests":
		return "请求"
	}
	return section
}

func (d *nativeWindow) workspaceImportCredentialLister() workspace.CredentialRefLister {
	refs := []string{}
	if d.live != nil && d.live.creds != nil {
		for _, e := range d.live.creds.List() {
			refs = append(refs, string(e.Ref))
		}
	}
	return workspace.RefListerFromEntries(refs)
}

func (d *nativeWindow) workspaceImportTrustProbe() workspace.TrustProbe {
	if d.sshLive != nil && d.sshLive.trust != nil {
		return workspace.StoreTrustProbe(d.sshLive.trust)
	}
	return nil
}

func (d *nativeWindow) openWorkspaceImportModal(path string, pkg *workspace.Package, plan *workspace.Plan, targetDir string, creds workspace.CredentialRefLister, trust workspace.TrustProbe) bool {
	if pkg == nil || plan == nil {
		return false
	}
	st := &workspaceImportModalState{path: path, targetDir: targetDir, pkg: pkg, plan: plan,
		creds: creds, trust: trust, rule: workspace.ConflictSkip,
		scrollbar: SlimScrollBarCore{Vertical: true, DPI: d.dpi}}
	ok := d.openModalFrame(modalWorkspaceImport, "导入 / 恢复工作区", d.px(620), d.px(520), func() {
		d.modal.workspaceImport = st
	})
	return ok
}

func (d *nativeWindow) workspaceImportSetRule(rule workspace.ConflictRule) {
	st := d.modal.workspaceImport
	if st == nil {
		return
	}
	for _, opt := range workspaceConflictOptions {
		if opt.rule == rule {
			st.rule = rule
			invalidatePopup(d.modal.hwnd, nil)
			return
		}
	}
}

func (d *nativeWindow) workspaceImportWheel(delta int32) {
	st := d.modal.workspaceImport
	if st == nil {
		return
	}
	step := int32(d.px(52))
	if delta > 0 {
		step = -step
	}
	next := min(st.maxScroll, max(0, st.scroll+step))
	if next != st.scroll {
		st.scroll = next
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) workspaceImportClick(x, y int32) bool {
	st := d.modal.workspaceImport
	if st == nil {
		return false
	}
	for i, r := range st.ruleRects {
		if inside(r, x, y) && i < len(workspaceConflictOptions) {
			d.workspaceImportSetRule(workspaceConflictOptions[i].rule)
			return true
		}
	}
	if inside(st.applyRect, x, y) || inside(st.recoverRect, x, y) {
		if st.busy {
			return true
		}
		if st.plan != nil && st.plan.PendingRecovery {
			d.workspaceImportRecover(st)
		} else {
			d.workspaceImportApply(st)
		}
		return true
	}
	if inside(st.cancelRect, x, y) {
		d.closeModal()
		return true
	}
	return false
}

func (d *nativeWindow) workspaceImportApply(st *workspaceImportModalState) {
	if st == nil || st.busy {
		return
	}
	if d.live == nil {
		st.note = "当前为演示模式，无法应用工作区备份"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	if st.plan == nil || st.plan.PendingRecovery {
		return
	}
	st.busy, st.note = true, "正在应用恢复…"
	invalidatePopup(d.modal.hwnd, nil)
	pkg, plan, target, rule := st.pkg, st.plan, st.targetDir, st.rule
	go func() {
		report, err := workspace.Apply(pkg, plan, target, workspace.ApplyOptions{Rule: rule})
		d.postToUI(func() {
			if d.modal.kind != modalWorkspaceImport || d.modal.workspaceImport != st {
				return
			}
			st.busy = false
			if err != nil {
				st.note = "应用恢复失败：" + err.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			d.closeModal()
			d.reloadWorkspaceAfterImport()
			msg := fmt.Sprintf("新增 %d · 覆盖 %d · 跳过 %d · 副本 %d", report.Added, report.Replaced, report.Skipped, report.Copied)
			if len(report.NeedsCredential) > 0 {
				msg += fmt.Sprintf("；%d 项连接需补录密码，请到对应连接补录凭据", len(report.NeedsCredential))
			}
			d.setToast(msg)
			d.invalidate()
		})
	}()
}

func (d *nativeWindow) workspaceImportRecover(st *workspaceImportModalState) {
	if st == nil || st.busy {
		return
	}
	st.busy, st.note = true, "正在恢复中断记录…"
	invalidatePopup(d.modal.hwnd, nil)
	target, pkg, creds, trust := st.targetDir, st.pkg, st.creds, st.trust
	go func() {
		_, err := workspace.RecoverPending(target)
		var plan *workspace.Plan
		if err == nil {
			plan, err = workspace.BuildPlan(pkg, target, creds, trust)
		}
		d.postToUI(func() {
			if d.modal.kind != modalWorkspaceImport || d.modal.workspaceImport != st {
				return
			}
			st.busy = false
			if err != nil {
				st.note = "恢复中断记录失败：" + err.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			st.plan = plan
			st.scroll = 0
			st.note = "已恢复中断记录，请确认计划后应用恢复"
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

func (d *nativeWindow) reloadWorkspaceAfterImport() {
	if d.live == nil {
		d.invalidate()
		return
	}
	if d.live.assets != nil {
		_ = d.live.assets.Reload()
	}
	if d.live.api != nil && d.live.api.store != nil {
		_ = d.live.api.store.Reload()
	}
	d.reloadLiveAssets()
	if d.live.api != nil {
		d.live.api.loadIntoUI(&d.app.api)
	}
	if d.liveDataDir != "" {
		d.initializeSSHHosts(d.liveDataDir)
		if d.sshLive != nil {
			if tr, err := sshcfg.Open(filepath.Join(d.liveDataDir, workspace.TrustFile)); err == nil {
				d.sshLive.trust = tr
			}
		}
	}
	if d.sshLive != nil {
		d.sshLive.refreshHosts()
	}
	// 聚合视图（资产页、首页）依赖 d.app.assets，导入后立即同步 API 集合与 SSH 主机。
	d.refreshAssetsFromModules()
	if d.app.module == moduleHome {
		d.enterHome()
	}
	d.invalidate()
}

func (d *nativeWindow) startWorkspaceExport() {
	if d.live == nil {
		d.setToast("当前为演示模式，无法导出工作区备份")
		return
	}
	owner := d.hwnd
	if d.settingsDlg.open && d.settingsDlg.hwnd != 0 {
		owner = d.settingsDlg.hwnd
	}
	dest := wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner: owner, Title: "导出工作区备份", DefFileName: workspace.PackageFileName(time.Now()),
		DefExt: "json", Filters: []string{"工作区备份 (*.json)", "*.json"},
		Flags: wapi.OFN_OVERWRITEPROMPT | wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
	if dest == "" {
		return
	}
	if !strings.HasSuffix(strings.ToLower(dest), ".opsworkspace.json") {
		dest += ".opsworkspace.json"
	}
	dir := d.workbenchDir()
	d.setToast("正在导出工作区备份…")
	go func() {
		pkg, err := workspace.Snapshot(dir)
		if err == nil {
			err = workspace.WritePackage(pkg, dest)
		}
		d.postToUI(func() {
			if err != nil {
				d.setToast("导出工作区备份失败：" + err.Error())
				return
			}
			c := pkg.Manifest.Counts
			d.setToast(fmt.Sprintf("已导出工作区备份：%d 个连接资产 · %d 个 API 集合 · %d 个环境 · %d 台 SSH 主机 → %s",
				c["assets"], c["collections"], c["environments"], c["trustHosts"], dest))
		})
	}()
}

func (d *nativeWindow) startWorkspaceImport() {
	if d.live == nil {
		d.setToast("当前为演示模式，无法导入工作区备份")
		return
	}
	owner := d.hwnd
	if d.settingsDlg.open && d.settingsDlg.hwnd != 0 {
		owner = d.settingsDlg.hwnd
	}
	path, ok := pickOwnedOpenFile(owner, "", "导入 / 恢复工作区", mustUTF16("工作区备份 (*.json)\x00*.json\x00\x00"))
	if !ok || path == "" {
		return
	}
	d.closeSettings()
	d.beginWorkspaceImport(path)
}

func (d *nativeWindow) beginWorkspaceImport(path string) {
	target := d.workbenchDir()
	creds := d.workspaceImportCredentialLister()
	trust := d.workspaceImportTrustProbe()
	d.setToast("正在读取工作区备份…")
	go func() {
		pkg, err := workspace.LoadPackage(path)
		if err == nil {
			var plan *workspace.Plan
			plan, err = workspace.BuildPlan(pkg, target, creds, trust)
			if err == nil {
				d.postToUI(func() {
					if !d.openWorkspaceImportModal(path, pkg, plan, target, creds, trust) {
						d.setToast("无法打开工作区导入预览")
					}
				})
				return
			}
		}
		d.postToUI(func() { d.setToast("读取工作区备份失败：" + err.Error()) })
	}()
}

func (d *nativeWindow) paintWorkspaceImportModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	st := d.modal.workspaceImport
	if st == nil {
		return
	}
	st.scrollbar.SetDPI(d.dpi)
	l := d.workspaceImportLayoutFor(r)
	p.textLeft(dc, box(px(24), px(14), r.Right-px(60), px(30)), p.panelTitle, pal.Text, "导入 / 恢复工作区")
	counts := map[string]int{}
	if st.pkg != nil && st.pkg.Manifest.Counts != nil {
		counts = st.pkg.Manifest.Counts
	}
	p.textLeft(dc, box(px(24), px(56), r.Right-px(48), px(20)), p.status, pal.Text2,
		fmt.Sprintf("备份包：连接资产 %d · API 集合 %d · 环境 %d · 请求 %d · SSH 主机 %d",
			counts["assets"], counts["collections"], counts["environments"], counts["requests"], counts["trustHosts"]))
	added, conflict, same := planCounts(st.plan)
	p.textLeft(dc, box(px(24), px(78), r.Right-px(48), px(20)), p.status, pal.Text2,
		fmt.Sprintf("新增 %d · 冲突 %d · 相同 %d", added, conflict, same))
	p.textLeft(dc, l.ruleLabel, p.status, c.Muted, "冲突策略")
	st.ruleRects = append(st.ruleRects[:0], l.ruleRects...)
	for i, opt := range workspaceConflictOptions {
		rr := l.ruleRects[i]
		active := st.rule == opt.rule
		if active {
			aaFillRoundRect(dc, p, rr, px(5), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, rr, px(5), pal.Accent, 1)
		} else {
			aaFillRoundRect(dc, p, rr, px(5), pal.Surface2)
			aaStrokeRoundRect(dc, p, rr, px(5), pal.Border, 1)
		}
		p.textCenter(dc, rr, p.status, condU32(active, pal.AccentText, pal.Text2), opt.label)
	}
	st.applyRect, st.cancelRect = l.applyRect, l.cancelRect
	st.recoverRect = st.applyRect

	body := l.body
	lines := []struct {
		text  string
		font  uintptr
		color uint32
		h     int32
	}{}
	if st.plan != nil {
		if len(st.plan.NeedsCredential) > 0 {
			lines = append(lines, struct {
				text  string
				font  uintptr
				color uint32
				h     int32
			}{"需补录凭据（" + itoa(len(st.plan.NeedsCredential)) + " 项）：" + truncateStr(strings.Join(st.plan.NeedsCredential, " · "), 160), p.status, c.Warning, px(26)})
		}
		if len(st.plan.NeedsTrust) > 0 {
			lines = append(lines, struct {
				text  string
				font  uintptr
				color uint32
				h     int32
			}{"需重新确认 SSH 主机指纹（" + itoa(len(st.plan.NeedsTrust)) + " 项）：" + truncateStr(strings.Join(st.plan.NeedsTrust, " · "), 160), p.status, c.Warning, px(26)})
		}
		for _, item := range st.plan.Items {
			color := pal.Text2
			if item.Action == "conflict" {
				color = c.Warning
			} else if item.Action == "add" {
				color = c.Success
			}
			text := fmt.Sprintf("%s · %s — %s", workspacePlanSectionLabel(item.Section), item.Name, workspacePlanActionLabel(item.Action))
			if item.Detail != "" {
				text += "：" + item.Detail
			}
			lines = append(lines, struct {
				text  string
				font  uintptr
				color uint32
				h     int32
			}{truncateStr(text, 180), p.status, color, px(24)})
		}
		if len(st.plan.Items) == 0 {
			lines = append(lines, struct {
				text  string
				font  uintptr
				color uint32
				h     int32
			}{"没有需要处理的条目", p.status, c.Muted, px(24)})
		}
		if st.plan.PendingRecovery {
			lines = append([]struct {
				text  string
				font  uintptr
				color uint32
				h     int32
			}{{fmt.Sprintf("上次导入尚未完成，请先点击「恢复中断记录」：%s", "需先恢复中断日志"), p.status, c.Danger, px(26)}}, lines...)
		}
	}
	if st.note != "" {
		lines = append(lines, struct {
			text  string
			font  uintptr
			color uint32
			h     int32
		}{st.note, p.status, c.Muted, px(24)})
	}
	total := int32(0)
	for _, ln := range lines {
		total += ln.h
	}
	total = max(total, body.Bottom-body.Top)
	st.maxScroll = max(0, total-(body.Bottom-body.Top))
	st.scroll = min(st.scroll, st.maxScroll)
	st.scrollbar.SetMetrics(int64(body.Bottom-body.Top), int64(total), int64(st.scroll))
	st.scrollbar.SetTrack(box(r.Right-px(16), body.Top, px(8), body.Bottom-body.Top))
	st.scrollbar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(body.Left), uintptr(body.Top), uintptr(body.Right-px(12)), uintptr(body.Bottom))
	}
	y := body.Top - st.scroll
	for i, ln := range lines {
		wr := box(body.Left, y, body.Right-body.Left-px(12), ln.h)
		if wr.Bottom > body.Top && wr.Top < body.Bottom {
			if i < len(lines) && (strings.HasPrefix(ln.text, "需补录凭据") || strings.HasPrefix(ln.text, "需重新确认") || strings.Contains(ln.text, "上次导入尚未完成")) {
				aaFillRoundRect(dc, p, inset(wr, 0, px(2)), px(5), c.WarningBg)
			}
			p.textLeft(dc, box(wr.Left+px(4), wr.Top, wr.Right-wr.Left-px(8), wr.Top+ln.h-wr.Top), ln.font, ln.color, ln.text)
		}
		y += ln.h
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	p.hLine(dc, px(24), l.footerTop, r.Right-px(48), c.SoftBorder)
	label := "应用恢复"
	if st.plan != nil && st.plan.PendingRecovery {
		label = "恢复中断记录"
	}
	aaFillRoundRect(dc, p, l.applyRect, px(5), c.Primary)
	p.textCenter(dc, l.applyRect, p.bodyStrong, c.PrimaryText, label)
	aaFillRoundRect(dc, p, l.cancelRect, px(5), pal.Surface2)
	aaStrokeRoundRect(dc, p, l.cancelRect, px(5), pal.Border, 1)
	p.textCenter(dc, l.cancelRect, p.status, pal.Text2, "取消")
}
