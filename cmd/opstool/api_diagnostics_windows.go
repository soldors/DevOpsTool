package main

import (
	"fmt"
	"strings"
	"time"

	"opstool/internal/core/httpsvc"
)

type apiTimeWindow struct{ start, end time.Time }

func (w apiTimeWindow) valid() bool { return !w.start.IsZero() && !w.end.Before(w.start) }
func (w apiTimeWindow) matches(at time.Time) bool {
	return !w.valid() || (!at.Before(w.start.Add(-time.Second)) && !at.After(w.end.Add(time.Second)))
}
func (w apiTimeWindow) label() string {
	return w.start.Local().Format("15:04:05.000") + " – " + w.end.Local().Format("15:04:05.000")
}

type apiTiming struct {
	label    string
	duration time.Duration
}

func (a *apiState) linkDiagnostics(out *apiResponse) {
	out.window = a.sendWindow
	if out.window.end.IsZero() {
		out.window.end = time.Now()
	}
	if out.elapsed == 0 && out.window.valid() {
		out.elapsed = out.window.end.Sub(out.window.start)
	}
	out.route, out.host = a.sendRoute, a.sendHost
}
func (out *apiResponse) measure(resp *httpsvc.Response) {
	if !resp.CompletedAt.IsZero() {
		out.window = apiTimeWindow{resp.CompletedAt.Add(-resp.Elapsed), resp.CompletedAt}
	}
	out.hops, out.reused = resp.Hops, resp.Reused
	for _, x := range []struct {
		bit   uint32
		label string
		v     time.Duration
	}{
		{httpsvc.StageDNSBit, "DNS", resp.StageDNS}, {httpsvc.StageConnectBit, "TCP", resp.StageConnect},
		{httpsvc.StageTLSBit, "TLS", resp.StageTLS}, {httpsvc.StageWriteBit, "发送", resp.StageWrite},
		{httpsvc.StageWaitBit, "等待", resp.StageWait}, {httpsvc.StageReadBit, "读取", resp.StageRead},
		{httpsvc.StageFirstByteBit, "首字节累计", resp.StageFirstByte},
	} {
		if resp.StagesCollected&x.bit != 0 {
			out.timing = append(out.timing, apiTiming{x.label, x.v})
		}
	}
}

func (d *nativeWindow) apiDiagnosticItems(kind string) []toolPopupItem {
	a := &d.app.api
	var items []toolPopupItem
	switch kind {
	case "api-report":
		r := a.lastReport
		if len(r.rows) == 0 {
			return nil
		}
		items = append(items, toolPopupItem{title: r.label + " · " + r.reason, sub: r.start.Format("01-02 15:04:05"), disabled: true}, toolPopupItem{title: r.summary(), sub: fmt.Sprintf("%.2f 秒", r.end.Sub(r.start).Seconds()), disabled: true},
			toolPopupItem{title: "导出 CSV…", sub: "点击记录查 SQL · 共 " + itoa(len(r.rows)) + " 条", value: "export"},
			toolPopupItem{title: "复制 Markdown 报告", sub: "贴入工单 / 飞书 / 钉钉", value: "markdown-copy"},
			toolPopupItem{title: "导出 Markdown 报告…", sub: "规范化表格 · 不含凭据与正文", value: "markdown-export"})
		for i, row := range r.rows {
			desc := row.reason
			if row.code > 0 {
				desc = fmt.Sprintf("%d · %.1f ms", row.code, float64(row.elapsed)/1e6)
				if row.checks > 0 {
					desc += fmt.Sprintf(" · 断言 %d/%d", row.passed, row.checks)
				}
			}
			items = append(items, toolPopupItem{title: row.status + " · " + row.name, sub: desc, value: "row:" + itoa(i), disabled: !row.window.valid()})
		}
	case "api-sql-window":
		for _, s := range d.app.tracer.sessions {
			items = append(items, toolPopupItem{title: s.connName, sub: s.status.label() + " · #" + itoa(s.id), value: "trace:" + itoa(s.id)})
		}
		if len(items) == 0 {
			return []toolPopupItem{{title: "打开追踪工作区", sub: "先开始追踪，再发送请求", value: "workspace"}}
		}
		items = append([]toolPopupItem{{title: "筛选追踪事件 · 前后各放宽 1 秒", sub: a.diagWindow.label(), disabled: true}}, items...)
	case "api-ssh-link":
		route, host := a.sshRoute, ""
		if a.response != nil && a.response.window.valid() {
			route, host = a.response.route, a.response.host
		} else if _, u, e := apiFlowURL(a.snapshotAPIRequest(), a.flowEnvironment()); e == nil {
			host = u.Hostname()
		}
		var rest []toolPopupItem
		for _, h := range d.app.ssh.hosts {
			it := toolPopupItem{title: h.name, sub: h.host + " · " + h.port, value: "ssh:" + h.id}
			if route != "" && h.id == route {
				it.title = "隧道 · " + it.title
				items = append([]toolPopupItem{it}, items...)
			} else if host != "" && strings.EqualFold(h.host, host) {
				it.title = "同主机 · " + it.title
				items = append(items, it)
			} else {
				rest = append(rest, it)
			}
		}
		items = append(items, rest...)
		if len(items) == 0 {
			return []toolPopupItem{{title: "打开 SSH 工作区", sub: "先添加主机", value: "workspace"}}
		}
	}
	head := 0
	if kind == "api-report" {
		head = 5
	} else if kind == "api-sql-window" {
		head = 1
	}
	n := len(items) - head
	if n <= 7 {
		return items
	}
	pages := (n + 6) / 7
	page := min(a.diagPage, pages-1)
	from := head + page*7
	result := append([]toolPopupItem(nil), items[:head]...)
	result = append(result, items[from:min(from+7, len(items))]...)
	return append(result, toolPopupItem{title: "上一页", value: "prev", disabled: page == 0}, toolPopupItem{title: "下一页", sub: fmt.Sprintf("%d / %d", page+1, pages), value: "next", disabled: page+1 == pages})
}

func (d *nativeWindow) apiDiagnosticAction(kind, v string) {
	a := &d.app.api
	switch v {
	case "prev", "next":
		if v == "prev" {
			a.diagPage = max(0, a.diagPage-1)
		} else {
			a.diagPage++
		}
		d.openToolPopup(kind, a.curlAnchor)
		return
	case "workspace":
		if kind == "api-ssh-link" {
			d.switchModule(moduleSSH)
		} else {
			d.switchModule(moduleTrace)
		}
		return
	case "export":
		r := a.lastReport
		path := d.saveAnyFileDialog("导出批量报告", "API-"+r.start.Format("20060102-150405")+".csv")
		if path != "" {
			if apiPublishText(path, string(r.csv()), false) != nil {
				d.setToast("写入失败，请选择新的文件名并检查权限")
			} else {
				d.setToast("已导出批量报告")
			}
		}
		return
	case "markdown-copy":
		r := a.lastReport
		if clipboardWriter(d.hwnd, r.markdown()) {
			d.setToast("已复制 Markdown 报告")
		} else {
			d.setToast("无法写入剪贴板，请重试")
		}
		return
	case "markdown-export":
		r := a.lastReport
		path := d.saveAnyFileDialog("导出 Markdown 报告", "API-"+r.start.Format("20060102-150405")+".md")
		if path != "" {
			if apiPublishText(path, r.markdown(), false) != nil {
				d.setToast("写入失败，请选择新的文件名并检查权限")
			} else {
				d.setToast("已导出 Markdown 报告")
			}
		}
		return
	}
	key, id, _ := strings.Cut(v, ":")
	switch key {
	case "row":
		i := atoiSafe(id)
		if i >= 0 && i < len(a.lastReport.rows) {
			a.diagWindow = a.lastReport.rows[i].window
			a.diagPage = 0
			d.openToolPopup("api-sql-window", a.curlAnchor)
		}
	case "trace":
		if !a.diagWindow.valid() {
			return
		}
		t := &d.app.tracer
		for i, s := range t.sessions {
			if s.id != atoiSafe(id) {
				continue
			}
			d.switchModule(moduleTrace)
			t.active = i
			t.selected = 0
			t.scroll = 0
			t.view.selectedID = ""
			s.apiWindow = a.diagWindow
			d.invalidate()
			return
		}
		d.setToast("追踪会话已关闭")
	case "ssh":
		h := d.sshHostByID(id)
		if h == nil {
			return
		}
		if !d.confirmAction("SSH 联动", "打开 "+h.name+"（"+h.host+":"+h.port+"）的终端，未连接时将发起连接。", "打开终端") {
			return
		}
		d.switchModule(moduleSSH)
		d.sshConnectOrActivate(id)
	}
}
