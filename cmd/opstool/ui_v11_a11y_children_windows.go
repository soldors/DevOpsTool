package main

// ui_v11_a11y_children_windows.go · V1101 子树数据层（可独立测试，不含 COM）。
//
// 真实 COM provider 的“子片段可被外部客户端遍历”在 v11 受宿主 provider 架构阻塞（见
// reports/deepseek/v11/V1101/PROGRESS-NOTES.md，标 PARTIAL）。本文件稳定交付其**数据源**：
// 从 v8 enumerateA11y()/buildAccessibleTree 派生要暴露的子节点（导航 Tab/执行/停止/只读文字），
// 计算每节点稳定 runtimeID 与屏幕矩形（client+窗口原点，单次换算），供 provider 直接消费。
// 纯函数，可单测，默认可回退 GDI。

// a11yExposedChild 是 provider 暴露的子片段数据（含稳定 runtimeID 与屏幕边界）。
type a11yExposedChild struct {
	RuntimeID []int
	Name      string
	Role      a11yRole
	Enabled   bool
	Selected  bool
	Rect      [4]int32 // x,y,w,h 客户区逻辑坐标（加窗口原点到屏幕）
}

// V1101 暴露层使用的 UIA ControlType 常量（供 provider 消费）。
const (
	uiaControlTypeTabV11    = 50019
	uiaControlTypeButtonV11 = 50000
	uiaControlTypeTextV11   = 50020
)

// childControlType 映射语义角色到 UIA ControlType。
func childControlType(r a11yRole) uintptr {
	switch r {
	case roleTab:
		return uiaControlTypeTabV11
	case roleButton:
		return uiaControlTypeButtonV11
	}
	return uiaControlTypeTextV11
}

// a11yRootSnapshot 返回当前语义树（仅当实验 provider 开启）。
func (d *nativeWindow) a11yRootSnapshot() (a11yNode, bool) {
	if d == nil || d.app == nil || !d.providerShouldActivate() {
		return a11yNode{}, false
	}
	return d.enumerateA11y(), true
}

// exposedChildrenData 从语义树派生要暴露的子节点，保持画面顺序，过滤白名单角色。
func (d *nativeWindow) exposedChildrenData() []a11yExposedChild {
	root, ok := d.a11yRootSnapshot()
	if !ok {
		return nil
	}
	var out []a11yExposedChild
	var walk func(n a11yNode)
	walk = func(n a11yNode) {
		for _, ch := range n.Children {
			if ch.Role == roleGroup && len(ch.Children) > 0 {
				walk(ch)
				continue
			}
			switch ch.Role {
			case roleTab, roleButton, roleText:
				out = append(out, a11yExposedChild{
					RuntimeID: append([]int{}, ch.RuntimeID...),
					Name:      ch.Name,
					Role:      ch.Role,
					Enabled:   ch.Enabled,
					Selected:  ch.Selected,
					Rect:      [4]int32{ch.X, ch.Y, ch.W, ch.H},
				})
			}
		}
	}
	walk(root)
	return out
}

// exposedChildScreenRect 把子节点客户区逻辑矩形加窗口原点到屏幕坐标（单次换算 D1236）。
func exposedChildScreenRect(ch a11yExposedChild, winX, winY int32) [4]float64 {
	return [4]float64{float64(winX + ch.Rect[0]), float64(winY + ch.Rect[1]), float64(ch.Rect[2]), float64(ch.Rect[3])}
}

// runtimeIDForChild 生成稳定 runtimeID：根哨兵 42 + 语义 path（D1231 不跨窗口复用：
// 根哨兵固定为窗口序号可选，这里用 42 前缀 + path 保证同一窗口内稳定、跨语义稳定）。
func runtimeIDForChild(ch a11yExposedChild) []int32 {
	ids := make([]int32, 0, len(ch.RuntimeID)+1)
	ids = append(ids, 42)
	for _, v := range ch.RuntimeID {
		ids = append(ids, int32(v))
	}
	return ids
}
