package main

// V602 · API 请求编辑工作流专用实现（GLM 本线）。
//
// 参数模型：查询参数按原始顺序与重复键解析/写回（不经过 map 乱序）；
// 编辑位复用 editField("pkey"/"pval") + editHeader（参数索引），不新增共享字段。
// 动作 api-pkey / api-pval / api-pdel / api-hdel 为本线命中；
// interaction dispatch 接线（跨线）见 reports/glm/v6/V602/INTEGRATION.md。

import (
	"net/url"
	"strings"
)

type apiParamRow struct {
	key, value string
	bare       bool // 原始形态无 "="（如 &flag）
}

// apiParseParams 按原始顺序解析查询参数（保留重复键与裸键）。
func apiParseParams(rawURL string) []apiParamRow {
	var rows []apiParamRow
	q := rawURL
	if i := strings.Index(q, "?"); i >= 0 {
		q = q[i+1:]
	} else {
		return rows
	}
	q = strings.TrimSuffix(q, "#")
	if h := strings.Index(q, "#"); h >= 0 {
		q = q[:h]
	}
	if q == "" {
		return rows
	}
	for _, part := range strings.Split(q, "&") {
		if part == "" {
			continue
		}
		if eq := strings.Index(part, "="); eq >= 0 {
			k, _ := url.QueryUnescape(part[:eq])
			v, _ := url.QueryUnescape(part[eq+1:])
			rows = append(rows, apiParamRow{key: k, value: v})
		} else {
			k, _ := url.QueryUnescape(part)
			rows = append(rows, apiParamRow{key: k, bare: true})
		}
	}
	return rows
}

// apiApplyParams 以原始顺序写回查询串（保留非查询部分与裸键）。
func apiApplyParams(rawURL string, rows []apiParamRow) string {
	head := rawURL
	if i := strings.Index(head, "?"); i >= 0 {
		head = head[:i]
	}
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.bare && r.value == "" {
			parts = append(parts, url.QueryEscape(r.key))
			continue
		}
		parts = append(parts, url.QueryEscape(r.key)+"="+url.QueryEscape(r.value))
	}
	if len(parts) == 0 {
		return head
	}
	return head + "?" + strings.Join(parts, "&")
}

// apiParamEdit 写回第 i 个参数的新键值（越界返回原文）。
func apiParamEdit(rawURL string, i int, key, value string) string {
	rows := apiParseParams(rawURL)
	if i < 0 || i >= len(rows) {
		return rawURL
	}
	rows[i].key, rows[i].value, rows[i].bare = key, value, false
	return apiApplyParams(rawURL, rows)
}

// apiParamDelete 删除第 i 个参数（越界返回原文）。
func apiParamDelete(rawURL string, i int) string {
	rows := apiParseParams(rawURL)
	if i < 0 || i >= len(rows) {
		return rawURL
	}
	rows = append(rows[:i], rows[i+1:]...)
	return apiApplyParams(rawURL, rows)
}

// apiParamAdd 追加参数（首个用 ?，其后 &；空值写成 key=）。
func apiParamAdd(rawURL, key, value string) string {
	rows := apiParseParams(rawURL)
	rows = append(rows, apiParamRow{key: key, value: value})
	return apiApplyParams(rawURL, rows)
}
