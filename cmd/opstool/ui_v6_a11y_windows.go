package main

// ui_v6_a11y_windows.go · V607 原生可访问性最小原型（可独立测试）。
//
// 设计：把当前自绘 UI 的语义（名称/角色/状态/焦点/边界）投影为可访问元素树
// accessibleTree，作为真实 UIA 服务端（需 COM UIAutomationCore，Win7 兼容与真机
// 读屏另验）的最小原型接口。默认不激活任何 COM provider —— 应用仍走原生 GDI 路径；
// 该模型用于：定义约束、客户端探测（dump）、以及供 Codex 在安全启用/回退后对接 UIA。
//
// 覆盖范围（D353 最小范围）：顶栏模块导航、SQL 执行/停止、生产/只读状态文字。
// Scintilla 子树为原生控件（其自身暴露 UIA），本模型不重复播报编辑器正文（D368）。

import (
	"fmt"
	"slices"
	"strings"
)

// a11yRole 是元素角色（映射 UIA ControlType 的语义子集）。
type a11yRole string

const a11yWindowName = "OpsTool 工作台"

const (
	roleTab      a11yRole = "Tab"      // 顶栏模块导航项
	roleButton   a11yRole = "Button"   // 执行/停止
	roleText     a11yRole = "Text"     // 状态文字（生产/只读/连接）
	roleDocument a11yRole = "Document" // Scintilla 编辑器（原生子树，不重复）
	roleGroup    a11yRole = "Group"    // 容器
)

// a11yElement 是可访问元素。
type a11yElement struct {
	Name       string   `json:"name"`
	Role       a11yRole `json:"role"`
	Enabled    bool     `json:"enabled"`
	Selected   bool     `json:"selected,omitempty"`
	Focused    bool     `json:"focused,omitempty"`
	Value      string   `json:"value,omitempty"` // 仅非敏感文本
	X, Y, W, H int32
	Children   []a11yElement `json:"children,omitempty"`
}

// accessibleTree 是当前 UI 的语义树（根为窗口分组）。
type accessibleTree struct {
	Root a11yElement
}

// buildAccessibleTree 从当前应用状态构造可访问树（D356 公共外壳根节点 + 最小范围）。
func (d *nativeWindow) buildAccessibleTree() accessibleTree {
	px := d.px
	w := d.px(1440)
	root := a11yElement{Name: a11yWindowName, Role: roleGroup, Enabled: true, X: 0, Y: 0, W: w, H: d.px(900)}

	// 顶栏导航分组（D353）：各模块 Tab，活动项 Selected。
	nav := a11yElement{Name: "模块导航", Role: roleGroup, Enabled: true, Y: d.px(0), H: d.px(46)}
	x := px(120)
	for _, m := range moduleOrder {
		nav.Children = append(nav.Children, a11yElement{
			Name: m.label(), Role: roleTab, Enabled: true, Selected: m == d.app.module,
			X: x, Y: 0, W: px(moduleNavWidth(m)), H: d.px(46),
		})
		x += px(moduleNavWidth(m))
	}
	root.Children = append(root.Children, nav)

	// SQL 模块：执行/停止 + 状态文字。
	if d.app.module == moduleSQL {
		s := d.app.currentSession()
		st := statusIdle
		if s != nil {
			st = s.status
		}
		running := st == statusRunning || st == statusConnecting || st == statusCanceling
		runEnabled := s != nil && !running && d.app.runningSession == -1
		stopEnabled := st == statusRunning || st == statusConnecting
		tools := a11yElement{Name: "查询操作", Role: roleGroup, Enabled: true, Y: d.px(106), H: d.px(32)}
		runName := "执行查询"
		if running {
			runName = "运行中（执行查询）"
		}
		tools.Children = append(tools.Children, a11yElement{Name: runName, Role: roleButton, Enabled: runEnabled})
		tools.Children = append(tools.Children, a11yElement{Name: "停止", Role: roleButton, Enabled: stopEnabled})
		root.Children = append(root.Children, tools)

		// 状态文字：生产/只读（D359 可朗读，非敏感）。
		if s != nil {
			if a := d.app.assetFor(s.assetID); a != nil {
				if a.env == envProd {
					root.Children = append(root.Children, a11yElement{Name: "生产环境", Role: roleText, Enabled: true, Value: a.name})
				}
				if a.readOnly {
					root.Children = append(root.Children, a11yElement{Name: "只读连接", Role: roleText, Enabled: true})
				}
				root.Children = append(root.Children, a11yElement{Name: "执行目标", Role: roleText, Enabled: true, Value: a.name + " / " + a.db})
			}
		}
		// 编辑器：原生 Scintilla 子树，本模型不重复播报正文（D368）。
		if _, ok := d.panes[d.sessionID()]; ok {
			root.Children = append(root.Children, a11yElement{Name: "SQL 编辑器", Role: roleDocument, Enabled: true})
		}
		// D34-04：对象详情（限定名 + 只读预览入口）与导出状态纳入可访问模型；
		// 只暴露名称与状态，不包含草稿、路径或凭据。
		if d.app.inspector && s != nil {
			meta := v34ObjectMetaFor(d)
			if meta.Qualified != "" {
				root.Children = append(root.Children, a11yElement{Name: "对象详情", Role: roleGroup, Enabled: true, Value: meta.Qualified})
			}
			for _, hit := range d.hits.regions {
				if slices.Contains(v34PreviewKinds[:], hit.action.kind) {
					root.Children = append(root.Children, a11yElement{Name: hit.label, Role: roleButton, Enabled: true})
				}
			}
		}
		for _, hit := range d.hits.regions {
			if hit.action.kind == "result-pane-toggle" {
				root.Children = append(root.Children, a11yElement{Name: hit.label, Role: roleButton, Enabled: true})
			}
		}
		if s.resultPaneExpanded() && s.result != nil && s.view.resultTab == 0 && s.result.status == statusDone {
			root.Children = append(root.Children, a11yElement{Name: "导出 CSV", Role: roleButton, Enabled: uiaCanExport(s, d.exportUI)})
		}
	}
	return accessibleTree{Root: root}
}

// dump 生成可读文本树（客户端探测/测试用，D352/D360）。
func (t accessibleTree) dump() string {
	var b strings.Builder
	var walk func(e a11yElement, depth int)
	walk = func(e a11yElement, depth int) {
		ind := strings.Repeat("  ", depth)
		state := ""
		if !e.Enabled {
			state += " [disabled]"
		}
		if e.Selected {
			state += " [selected]"
		}
		if e.Focused {
			state += " [focused]"
		}
		val := ""
		if e.Value != "" {
			val = " = " + e.Value
		}
		fmt.Fprintf(&b, "%s%s (%s)%s%s\n", ind, e.Name, e.Role, val, state)
		for _, ch := range e.Children {
			walk(ch, depth+1)
		}
	}
	walk(t.Root, 0)
	return b.String()
}

// find 按名称在树中查找元素（客户端探测辅助）。
func (t accessibleTree) find(name string) (a11yElement, bool) {
	var found a11yElement
	ok := false
	var walk func(e a11yElement)
	walk = func(e a11yElement) {
		if ok {
			return
		}
		if e.Name == name {
			found, ok = e, true
			return
		}
		for _, ch := range e.Children {
			walk(ch)
		}
	}
	walk(t.Root)
	return found, ok
}

// count 返回元素总数（含根）。
func (t accessibleTree) count() int {
	n := 0
	var walk func(e a11yElement)
	walk = func(e a11yElement) {
		n++
		for _, ch := range e.Children {
			walk(ch)
		}
	}
	walk(t.Root)
	return n
}
