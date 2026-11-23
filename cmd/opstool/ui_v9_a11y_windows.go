package main

import "math"

// a11yParent 返回 parentRuntimeID 对应的父节点；根(ok=false 表示无父)。
func a11yParent(root a11yNode, target []int) (a11yNode, bool) {
	if len(target) <= 1 {
		return a11yNode{}, false // 根无父
	}
	want := target[:len(target)-1]
	if node, ok := a11yFindByRuntimeID(root, want); ok {
		return node, true
	}
	return a11yNode{}, false
}

// a11yFindByRuntimeID 按 RuntimeID 精确查找节点。
func a11yFindByRuntimeID(n a11yNode, id []int) (a11yNode, bool) {
	if runtimeIDEq(n.RuntimeID, id) {
		return n, true
	}
	for _, ch := range n.Children {
		if got, ok := a11yFindByRuntimeID(ch, id); ok {
			return got, true
		}
	}
	return a11yNode{}, false
}

// runtimeIDEq 比较两个 RuntimeID 是否相等。
func runtimeIDEq(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// a11yChildCount 返回直接子节点数。
func a11yChildCount(n a11yNode) int { return len(n.Children) }

// a11yChildAt 返回第 idx 个直接子节点（Navigate children 顺序）。
func a11yChildAt(n a11yNode, idx int) (a11yNode, bool) {
	if idx < 0 || idx >= len(n.Children) {
		return a11yNode{}, false
	}
	return n.Children[idx], true
}

// a11yScreenBounds 把节点 client 矩形加上窗口原点转换为屏幕矩形。
func a11yScreenBounds(n a11yNode, winX, winY int32) a11yNode {
	n.X += winX
	n.Y += winY
	return n
}

// a11yVisibleTree 返回移除零矩形（隐藏/未布局）节点后的可访问树。
// 零面积节点不暴露给客户端（D878 隐藏区域移除焦点/不可选元素）。
func a11yVisibleTree(n a11yNode) a11yNode {
	out := n
	out.Children = nil
	for _, ch := range n.Children {
		if ch.W <= 0 || ch.H <= 0 {
			continue
		}
		out.Children = append(out.Children, a11yVisibleTree(ch))
	}
	return out
}

// a11yScaleRect 按 dpi/96 缩放节点矩形（模拟高 DPI 校对）。
func a11yScaleRect(n a11yNode, dpi int32) a11yNode {
	s := func(v int32) int32 { return int32(math.Round(float64(v) * float64(dpi) / 96)) }
	n.X, n.Y, n.W, n.H = s(n.X), s(n.Y), s(n.W), s(n.H)
	return n
}
