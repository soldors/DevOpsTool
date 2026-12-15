package main

import (
	"github.com/twgh/xcgui/wapi"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"unsafe"
)

const traceLocalButton = 6

func validateTracerIP(value string) string {
	v := strings.TrimSpace(value)
	if v != "" {
		if a, err := netip.ParseAddr(v); err != nil || a.Zone() != "" {
			return "请输入有效的 IPv4 或 IPv6 地址，留空表示不限"
		}
	}
	return ""
}

func (d *nativeWindow) showTraceClientFilter(field string) {
	draft := d.app.tracer.advancedDraft
	kind, title, help, value := modalTraceHost, "客户端主机", "按主机名筛选，点击刷新填入本机名，留空不限", draft.ClientHost
	var validate func(string) string
	if field == tracerAdvIP {
		kind, title, help, value = modalTraceIP, "客户端 IP", "仅匹配有地址的事件，留空不限。点击刷新获取或切换本机 IP", draft.ClientIP
		validate = validateTracerIP
	}
	d.showModalValidated(kind, title, help, value, "", false, "", "", "确定", validate, func(text string, _ bool) {
		d.tracerSetAdvancedField(field, text)
		d.reopenTracerAdvanced()
	})
}

func (d *nativeWindow) traceLocalRect() wapi.RECT {
	m := &d.modal
	if m.kind != modalTraceHost && m.kind != modalTraceIP {
		return wapi.RECT{}
	}
	r := m.editRect
	return box(r.Right+d.px(8), r.Top, d.px(30), r.Bottom-r.Top)
}
func (d *nativeWindow) paintTraceLocalButton(dc uintptr) {
	r := d.traceLocalRect()
	pal, p := d.ws(), d.painter
	fill := pal.Surface2
	if d.modal.hover == traceLocalButton {
		fill = pal.AccentSoft
	}
	aaFillRoundRect(dc, p, r, d.px(RadiusControl), fill)
	aaStrokeRoundRect(dc, p, r, d.px(RadiusControl), pal.Border, 1)
	v4RefreshIcon(dc, insetRect(r, d.px(7), d.px(7)), pal.Accent)
	hint := d.modal.localHint
	if hint == "" && d.modal.kind == modalTraceIP {
		hint = "请核对客户端出口地址。代理或 NAT 可能改变数据库看到的 IP。"
	}
	if d.modal.inlineErr == "" {
		p.textLeft(dc, box(d.modal.editRect.Left, r.Bottom+d.px(5), r.Right-d.modal.editRect.Left, d.px(20)), p.status, pal.Text2, hint)
	}
}

func traceLocalIPs() []string {
	raw, _ := net.InterfaceAddrs()
	var ips []netip.Addr
	for _, a := range raw {
		if addr, ok := a.(*net.IPNet); ok {
			ip, valid := netip.AddrFromSlice(addr.IP)
			if valid && ip.Unmap().IsGlobalUnicast() {
				ips = append(ips, ip.Unmap())
			}
		}
	}
	slices.SortFunc(ips, netip.Addr.Compare)
	var out []string
	for _, ip := range slices.Compact(ips) {
		out = append(out, ip.String())
	}
	return out
}

func (d *nativeWindow) fillTraceLocal() {
	m := &d.modal
	if m.edit == 0 {
		return
	}
	m.inlineErr, m.localHint = "", ""
	var value string
	switch m.kind {
	case modalTraceHost:
		value, _ = os.Hostname()
		if value == "" {
			m.inlineErr = "无法获取本机名，请手动输入"
		}
	case modalTraceIP:
		ips := traceLocalIPs()
		if len(ips) == 0 {
			m.inlineErr = "未找到可用的本机 IP，请手动输入"
			break
		}
		i := (slices.Index(ips, strings.TrimSpace(d.modalValue())) + 1) % len(ips)
		value = ips[i]
		m.localHint = "本机地址 " + itoa(i+1) + " / " + itoa(len(ips))
		if len(ips) > 1 {
			m.localHint += "，再次点击刷新切换地址"
		}
	default:
		return
	}
	if value != "" {
		wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value))))
	}
	wapi.SetFocus(m.edit)
	invalidatePopup(m.hwnd, nil)
}
