package main

// ui_v8_a11y_windows.go · V807 实验性原生 UIA provider 的可枚举模型（隔离、默认可回退 GDI）。
//
// 在 v6 语义树（ui_v6_a11y_windows.go buildAccessibleTree）之上，本文件提供“provider 形状”
// 的可枚举数据：稳定运行时 ID（RuntimeID）、根/子层级、Name/Role/Enabled/Focused/Bounds，
// 并显式排除敏感/API/终端信息。真实 COM IRawElementProviderSimple 服务端与 WM_GETOBJECT
// 挂载属共享接线（Codex）；本模型是其数据源，可独立测试，且默认不激活（保持 GDI）。

import "fmt"

// a11yNode 是 provider 可枚举节点（供真实 provider 映射）。
type a11yNode struct {
	RuntimeID  []int // 稳定运算时 ID（根为 [42]，子为 [42, i...]）
	Name       string
	Role       a11yRole
	Enabled    bool
	Selected   bool
	Focused    bool
	X, Y, W, H int32
	Children   []a11yNode
}

// a11yProviderEnabled 报告实验 provider 是否启用（默认 false）。
func (d *nativeWindow) a11yProviderEnabled() bool { return d.uiaExperimental }

// setUIAExperimental 切换实验 provider；关闭即回退 GDI（无残留）。
func (d *nativeWindow) setUIAExperimental(on bool) { d.uiaExperimental = on }

// uiaExperimentalEnabled 与 a11yProviderEnabled 等价的显式查询。
func (d *nativeWindow) uiaExperimentalEnabled() bool { return d.uiaExperimental }

// enumerateA11y 从语义树构建可枚举 provider 节点树（根 runtimeID 固定 [42]），
// 并在生成时过滤敏感/内部信息（D665/D673）。仅包含用户可见合成标签。
func (d *nativeWindow) enumerateA11y() a11yNode {
	tree := d.buildAccessibleTree()
	var build func(e a11yElement, id []int) a11yNode
	build = func(e a11yElement, id []int) a11yNode {
		n := a11yNode{
			RuntimeID: append([]int{}, id...),
			Name:      sanitizeA11yName(e.Name),
			Role:      e.Role, Enabled: e.Enabled, Selected: e.Selected, Focused: e.Focused,
			X: e.X, Y: e.Y, W: e.W, H: e.H,
		}
		for i, ch := range e.Children {
			n.Children = append(n.Children, build(ch, append(append([]int{}, id...), i)))
		}
		return n
	}
	return build(tree.Root, []int{42})
}

// sanitizeA11yName 过滤可能泄露的敏感/内部值：只保留用户可见合成信息与公开标签。
// 命中凭据/连接串/密码等哨兵词时以通用标签替换。
func sanitizeA11yName(name string) string {
	for _, bad := range []string{"password", "secret", "token", "cred://", "postgres://", "sslmode="} {
		if containsFold(name, bad) {
			return "（已隐藏）"
		}
	}
	return name
}

// a11yEnumCount 返回可枚举节点总数（含根）。
func (n a11yNode) count() int {
	c := 1
	for _, ch := range n.Children {
		c += ch.count()
	}
	return c
}

// a11yEnumFind 按 Name 查找节点（测试/客户端探测辅助）。
func (n a11yNode) find(name string) (a11yNode, bool) {
	if n.Name == name {
		return n, true
	}
	for _, ch := range n.Children {
		if got, ok := ch.find(name); ok {
			return got, true
		}
	}
	return a11yNode{}, false
}

// dumpEnum 生成可读的 provider 枚举文本（运行 ID + 角色 + 状态 + 边界）。
func (n a11yNode) dumpEnum() string {
	out := ""
	var walk func(x a11yNode, depth int)
	walk = func(x a11yNode, depth int) {
		ind := ""
		for i := 0; i < depth; i++ {
			ind += "  "
		}
		state := ""
		if !x.Enabled {
			state += " [disabled]"
		}
		if x.Selected {
			state += " [selected]"
		}
		if x.Focused {
			state += " [focused]"
		}
		out += fmt.Sprintf("%s%v %s (%s) rect=(%d,%d,%d,%d)%s\n", ind, x.RuntimeID, x.Name, x.Role, x.X, x.Y, x.W, x.H, state)
		for _, ch := range x.Children {
			walk(ch, depth+1)
		}
	}
	walk(n, 0)
	return out
}
