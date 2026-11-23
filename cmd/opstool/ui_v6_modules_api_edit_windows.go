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
	key, value       string
	rawKey, rawValue string
	bare             bool
}

func decodeQueryPart(part string) string {
	value, err := url.QueryUnescape(part)
	if err != nil {
		return part
	}
	return value
}

func apiParseParams(rawURL string) []apiParamRow {
	withoutFragment, _, _ := strings.Cut(rawURL, "#")
	_, query, _ := strings.Cut(withoutFragment, "?")
	var rows []apiParamRow
	for _, part := range strings.Split(query, "&") {
		if part == "" {
			continue
		}
		key, value, hasValue := strings.Cut(part, "=")
		rows = append(rows, apiParamRow{
			key: decodeQueryPart(key), value: decodeQueryPart(value),
			rawKey: key, rawValue: value, bare: !hasValue,
		})
	}
	return rows
}

func encodeAPIQueryPart(value, raw string) string {
	if value == decodeQueryPart(raw) {
		return raw
	}
	var encoded strings.Builder
	pos := 0
	for _, match := range varRefPattern.FindAllStringIndex(value, -1) {
		encoded.WriteString(url.QueryEscape(value[pos:match[0]]))
		encoded.WriteString(value[match[0]:match[1]])
		pos = match[1]
	}
	encoded.WriteString(url.QueryEscape(value[pos:]))
	return encoded.String()
}

// apiApplyParams keeps the fragment, unchanged encodings and variable references.
func apiApplyParams(rawURL string, rows []apiParamRow) string {
	withoutFragment, fragment, hasFragment := strings.Cut(rawURL, "#")
	head, _, _ := strings.Cut(withoutFragment, "?")
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		key := encodeAPIQueryPart(r.key, r.rawKey)
		if r.bare && r.value == "" {
			parts = append(parts, key)
		} else {
			parts = append(parts, key+"="+encodeAPIQueryPart(r.value, r.rawValue))
		}
	}
	if len(parts) > 0 {
		head += "?" + strings.Join(parts, "&")
	}
	if hasFragment {
		head += "#" + fragment
	}
	return head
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
