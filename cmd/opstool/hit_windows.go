package main

// D02–D19 · 命中区域注册与动作分发。
//
// 每次重绘时，绘制代码通过 addHit 登记可点击/可聚焦区域（物理像素 + 动作）。
// 鼠标与键盘事件在此查表分派。同时维护焦点链，支持 Tab 顺序与方向键。

import "github.com/twgh/xcgui/wapi"

// action 由一个种类和若干参数组成，用字符串编码便于调试。
type action struct {
	kind      string
	a, b      string
	n         int
	catalog   catalogRowScope
	resultRow resultRowHit
}

type resultRowHit struct {
	snapshot    *resultSnapshot
	sessionID   int
	sourceIndex int
}

func act(kind string, a string, n int) action { return action{kind: kind, a: a, n: n} }
func act2(kind, a, b string) action           { return action{kind: kind, a: a, b: b} }

type hitRegion struct {
	rect   wapi.RECT
	action action
	focus  bool // 是否进入键盘焦点链
	label  string
}

// hitRegistry 属于 nativeWindow，每帧重建。
type hitRegistry struct {
	regions []hitRegion
}

func (h *hitRegistry) reset() {
	clear(h.regions)
	h.regions = h.regions[:0]
}

func (h *hitRegistry) add(rect wapi.RECT, a action, label string) {
	h.regions = append(h.regions, hitRegion{rect: rect, action: a, label: label})
}

func (h *hitRegistry) addFocus(rect wapi.RECT, a action, label string) {
	h.regions = append(h.regions, hitRegion{rect: rect, action: a, focus: true, label: label})
}

// at 返回包含点 (x,y) 的最上层区域（后加入者优先）。
func (h *hitRegistry) at(x, y int32) (hitRegion, bool) {
	for i := len(h.regions) - 1; i >= 0; i-- {
		r := h.regions[i].rect
		if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
			return h.regions[i], true
		}
	}
	return hitRegion{}, false
}

// focusAt 返回可聚焦区域及其在聚焦链中的序号。
func (h *hitRegistry) focusIndex(x, y int32) int {
	idx := -1
	for i := range h.regions {
		if !h.regions[i].focus {
			continue
		}
		idx++
		r := h.regions[i].rect
		if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
			return idx
		}
	}
	return -1
}

func (h *hitRegistry) focusCount() int {
	n := 0
	for i := range h.regions {
		if h.regions[i].focus {
			n++
		}
	}
	return n
}

func (h *hitRegistry) focusRect(index int) (hitRegion, bool) {
	idx := -1
	for i := range h.regions {
		if !h.regions[i].focus {
			continue
		}
		idx++
		if idx == index {
			return h.regions[i], true
		}
	}
	return hitRegion{}, false
}

func inside(r wapi.RECT, x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}
