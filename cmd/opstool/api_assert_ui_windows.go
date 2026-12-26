package main

// api_assert_ui_windows.go · 断言编辑界面（阶段三·3）：按请求新增/编辑/删除断言。
//
// 复用已交付的 apiAssert 模型、encodeAPIAsserts 持久化与 evaluateAPIAsserts 评估。
// 断言编辑作用于当前请求的 spec.asserts，保存后写回 store；发送时冻结该请求断言。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// apiAssertKindLabel 返回断言类型展示名。
func apiAssertKindLabel(k apiAssertKind) string {
	switch k {
	case apiAssertStatus:
		return "状态码"
	case apiAssertHeader:
		return "响应头"
	case apiAssertJSON:
		return "JSON 路径"
	case apiAssertXML:
		return "XML"
	}
	return string(k)
}

// apiAssertOpLabel 返回比较符展示名。
func apiAssertOpLabel(op string) string {
	switch op {
	case "!=":
		return "≠"
	case "contains":
		return "包含"
	case "exists":
		return "存在"
	}
	return "="
}

// paintAPIAsserts 绘制断言列表与操作栏。
func (d *nativeWindow) paintAPIAsserts(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	spec := d.app.api.activeRequestSpec()
	if spec == nil {
		p.textCenter(dc, r, p.status, c.Muted, "请选择或保存一个请求后再添加断言")
		return
	}
	// 操作栏
	addR := box(r.Left, r.Top, px(110), px(26))
	d.toolbarAction(dc, addR, "＋ 添加断言", true, d.hoverIn(addR))
	d.hits.addFocus(addR, act("api-assert-add", "", 0), "添加一条断言")
	// 列表
	rowH := px(30)
	y := r.Top + px(34)
	if len(spec.asserts) == 0 {
		p.textLeft(dc, box(r.Left, y, r.Right-r.Left, px(20)), p.status, c.Muted,
			"暂无断言。可断言状态码、响应头或 JSON 路径（发送后逐条显示通过/失败）。")
		return
	}
	for i, a := range spec.asserts {
		if y+rowH > r.Bottom {
			break
		}
		row := box(r.Left, y, r.Right-r.Left, rowH)
		if i%2 == 1 {
			p.fillRect(dc, row, d.ws().Surface2)
		}
		label := apiAssertKindLabel(a.Kind)
		if a.Kind == apiAssertStatus {
			label += " " + apiAssertOpLabel(a.Op) + " " + a.Value
		} else {
			label += " " + a.Key + " " + apiAssertOpLabel(a.Op)
			if a.Op != "exists" {
				label += " " + a.Value
			}
		}
		status, color := "待验证", c.Muted
		if resp := d.app.api.response; resp != nil && i < len(resp.assertResults) && resp.assertResults[i].Assert == a {
			result := resp.assertResults[i]
			if result.Pass {
				status, color = "通过", c.Success
			} else {
				status, color = "失败", c.Danger
				label += " · " + result.Reason
			}
		}
		p.textLeft(dc, box(row.Left+px(6), row.Top, px(48), rowH), p.status, color, status)
		p.textLeft(dc, box(row.Left+px(56), row.Top, row.Right-row.Left-px(90), rowH), p.table, c.Text, label)
		// 删除按钮
		delR := box(row.Right-px(30), row.Top+px(3), px(24), px(24))
		if d.hoverIn(delR) {
			aaFillRoundRect(dc, p, delR, px(5), c.Danger)
		}
		p.textCenter(dc, delR, p.status, c.Muted, "✕")
		d.hits.addFocus(delR, act2("api-assert-del", itoa(i), ""), "删除此断言")
		y += rowH
	}
}

// apiAssertKindIndex / value 映射，供添加弹窗。
var apiAssertKindCycle = []apiAssertKind{apiAssertStatus, apiAssertHeader, apiAssertJSON, apiAssertXML}

// addAPIAssert 打开添加断言输入（简化为一行 "类型|key|op|value" 文本，降低 UI 复杂度但真实可操作）。
func (d *nativeWindow) addAPIAssert() {
	spec := d.app.api.activeRequestSpec()
	if spec == nil {
		d.setToast("请先选择请求")
		return
	}
	d.showModal(modalInput, "添加断言", "输入：类型|键|比较符|期望值", "status||=|200", "", false,
		"类型：status/header/json/xml；比较符：=、!=、contains、exists（status 无需 key）。例：json|data.id|=|7；xml|//Code|=|OK", "", "添加",
		func(text string, _ bool) {
			d.applyAPIAssertInput(text)
		})
}

// parseAPIAssertInput 解析 "类型|键|比较符|期望值"。
func parseAPIAssertInput(text string) (apiAssert, bool) {
	parts := strings.Split(text, "|")
	if len(parts) < 2 {
		return apiAssert{}, false
	}
	get := func(i int) string {
		if i < len(parts) {
			return strings.TrimSpace(parts[i])
		}
		return ""
	}
	kind := apiAssertKind(strings.ToLower(get(0)))
	if kind != apiAssertStatus && kind != apiAssertHeader && kind != apiAssertJSON && kind != apiAssertXML {
		return apiAssert{}, false
	}
	a := apiAssert{Kind: kind, Key: get(1), Op: get(2), Value: get(3)}
	if a.Op == "" {
		a.Op = "="
	}
	if kind == apiAssertStatus && a.Value == "" {
		return apiAssert{}, false
	}
	if kind != apiAssertStatus && a.Key == "" {
		return apiAssert{}, false
	}
	return a, true
}

// applyAPIAssertInput 解析并保存一条断言（写回 store）。
func (d *nativeWindow) applyAPIAssertInput(text string) bool {
	a, ok := parseAPIAssertInput(text)
	if !ok {
		d.setToast("断言格式有误：用 类型|键|比较符|期望值")
		return false
	}
	spec := d.app.api.activeRequestSpec()
	if spec == nil {
		d.setToast("请先选择请求")
		return false
	}
	spec.asserts = append(spec.asserts, a)
	d.persistAPIAsserts(spec)
	d.setToast("已添加断言")
	d.invalidate()
	return true
}

// deleteAPIAssertAt 删除指定下标断言并写回 store。
func (d *nativeWindow) deleteAPIAssertAt(index int) bool {
	spec := d.app.api.activeRequestSpec()
	if spec == nil || index < 0 || index >= len(spec.asserts) {
		return false
	}
	spec.asserts = append(spec.asserts[:index], spec.asserts[index+1:]...)
	d.persistAPIAsserts(spec)
	d.setToast("已删除断言")
	d.invalidate()
	return true
}

// persistAPIAsserts 把当前请求的断言持久化（live 模式）；内存已更新，失败提示但保留内存以便重试。
func (d *nativeWindow) persistAPIAsserts(spec *apiRequestSpec) {
	if d.live == nil || !d.app.api.liveMode || spec == nil {
		return
	}
	collID := d.app.api.activeCollectionID()
	if collID == "" {
		return
	}
	req := apiConfigFromSpec(collID, *spec)
	if err := d.live.api.store.SaveRequest(req); err != nil {
		d.setToast("断言保存失败：" + err.Error())
	}
}

// freezeAssertionsForSend 返回当前请求断言快照（发送时冻结，随即可评估）。
func (d *nativeWindow) freezeAssertionsForSend() []apiAssert {
	spec := d.app.api.activeRequestSpec()
	if spec == nil || len(spec.asserts) == 0 {
		return nil
	}
	out := make([]apiAssert, len(spec.asserts))
	copy(out, spec.asserts)
	return out
}
