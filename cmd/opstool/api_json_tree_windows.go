package main

import (
	"encoding/json"
	"errors"
	"github.com/twgh/xcgui/wapi"
	"io"
	"strconv"
	"strings"
)

type apiJSONNode struct {
	depth, end int
	key, value string
	folded     bool
}

// Token decoding preserves document order, duplicate keys and numeric spelling.
func parseAPIJSONTree(raw string) ([]apiJSONNode, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var nodes []apiJSONNode
	var walk func(int, string) error
	walk = func(depth int, key string) error {
		if depth > 128 || len(nodes) >= 50000 {
			return errors.New("JSON 超过树视图限制（128 层或 5 万节点）")
		}
		tok, err := dec.Token()
		if err != nil {
			return errors.New("JSON 格式无效")
		}
		i := len(nodes)
		nodes = append(nodes, apiJSONNode{depth: depth, key: key, end: i + 1})
		switch v := tok.(type) {
		case json.Delim:
			nodes[i].value = string(v)
			for j := 0; dec.More(); j++ {
				k := strconv.Itoa(j)
				if v == '{' {
					name, err := dec.Token()
					var ok bool
					k, ok = name.(string)
					if err != nil || !ok {
						return errors.New("对象键无效")
					}
				}
				if err := walk(depth+1, k); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return errors.New("JSON 容器未闭合")
			}
			nodes[i].end = len(nodes)
		case string:
			b, _ := json.Marshal(v)
			nodes[i].value = string(b)
		case json.Number:
			nodes[i].value = v.String()
		case bool:
			nodes[i].value = strconv.FormatBool(v)
		case nil:
			nodes[i].value = "null"
		}
		return nil
	}
	if err := walk(0, ""); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("JSON 末尾存在多余内容")
	}
	return nodes, nil
}

func (d *nativeWindow) paintAPIJSONTree(dc uintptr, r wapi.RECT) {
	a, p, px := &d.app.api, d.painter, d.px
	c := p.col()
	nodes := a.response.tree
	h := px(22)
	visible := max(1, int((r.Bottom-r.Top)/h))
	count := 0
	for i := 0; i < len(nodes); count++ {
		if nodes[i].folded {
			i = nodes[i].end
		} else {
			i++
		}
	}
	a.respScrollLimit = max(0, count-visible)
	a.respScroll = min(max(0, a.respScroll), a.respScrollLimit)
	d.paintResponseScroll(dc, r, visible, count)
	r.Right -= px(9)
	y := r.Top
	var arrays [129]bool
	for i, n := 0, 0; i < len(nodes) && y+h <= r.Bottom; n++ {
		id := i
		node := nodes[i]
		arrays[node.depth] = node.value == "["
		i++
		if node.folded {
			i = node.end
		}
		if n < a.respScroll {
			continue
		}
		row := box(r.Left, y, r.Right-r.Left, h)
		if d.hoverIn(row) {
			p.fillRect(dc, row, d.ws().AccentSoft)
		}
		x := min(px(6+int32(node.depth)*15), (row.Right-row.Left)/2)
		prefix := "  "
		label := node.value
		color := c.Text
		if node.end > id+1 {
			prefix = "▾ "
			if node.folded {
				prefix = "▸ "
			}
			color = c.Accent
			if label == "{" {
				label = "{ … }"
			} else {
				label = "[ … ]"
			}
			d.hits.addFocus(row, act("api-tree-fold", "", id), "展开或折叠")
		} else {
			if label == "{" {
				label = "{}"
			} else if label == "[" {
				label = "[]"
			}
			d.hits.addFocus(row, act("api-tree-copy", "", id), "复制 JSON 值")
		}
		if id != 0 {
			if arrays[node.depth-1] {
				label = "[" + node.key + "]  " + label
			} else {
				label = strconv.Quote(node.key) + ": " + label
			}
		}
		p.textLeft(dc, box(row.Left+x, y, row.Right-row.Left-x, h), p.code, color, prefix+label)
		y += h
	}
}

func (d *nativeWindow) apiTreeAction(id int, copyValue bool) {
	a := &d.app.api
	if a.respMode != "树形" || a.response == nil || id < 0 || id >= len(a.response.tree) {
		return
	}
	node := &a.response.tree[id]
	if copyValue {
		value := node.value
		if value == "[" {
			value = "[]"
		} else if value == "{" {
			value = "{}"
		}
		if clipboardWriter(d.hwnd, value) {
			d.setToast("已复制 JSON 值")
		}
	} else {
		node.folded = !node.folded
		d.invalidate()
	}
}
