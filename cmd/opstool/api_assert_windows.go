package main

// api_assert_windows.go · 请求断言：状态码 / 响应头 / JSON 路径（阶段三）。
//
// 断言按请求保存于 apiRequestSpec.asserts；发送成功后逐条评估，显示通过/失败及原因。
// 响应被截断或非 JSON 时明确提示受影响断言。纯函数，便于单测。

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// apiAssertKind 是断言类型。
type apiAssertKind string

const (
	apiAssertStatus apiAssertKind = "status"
	apiAssertHeader apiAssertKind = "header"
	apiAssertJSON   apiAssertKind = "json"
	apiAssertXML    apiAssertKind = "xml"
)

// apiAssert 是一条断言定义。
type apiAssert struct {
	Kind  apiAssertKind
	Key   string // header 名 或 json 路径（a.b.c / a[0].b）
	Op    string // =, !=, contains, exists
	Value string
}

// apiAssertResult 是一条断言的评估结果。
type apiAssertResult struct {
	Assert apiAssert
	Pass   bool
	Reason string
}

// evaluateAPIAsserts 依据响应评估断言列表。
func evaluateAPIAsserts(asserts []apiAssert, resp *apiResponse) []apiAssertResult {
	if len(asserts) == 0 {
		return nil
	}
	var parsed any
	jsonParsed := false
	needJSON := false
	for _, a := range asserts {
		if a.Kind == apiAssertJSON {
			needJSON = true
			break
		}
	}
	if needJSON && resp != nil && !resp.truncate && strings.TrimSpace(resp.body) != "" {
		var v any
		if err := json.Unmarshal([]byte(resp.body), &v); err == nil {
			parsed, jsonParsed = v, true
		}
	}
	out := make([]apiAssertResult, 0, len(asserts))
	for _, a := range asserts {
		out = append(out, evaluateOneAssert(a, resp, parsed, jsonParsed))
	}
	return out
}

func evaluateOneAssert(a apiAssert, resp *apiResponse, parsed any, jsonParsed bool) apiAssertResult {
	res := apiAssertResult{Assert: a}
	if resp == nil {
		res.Reason = "无响应可评估"
		return res
	}
	if resp.err != "" {
		res.Reason = "请求失败，无法评估"
		return res
	}
	switch a.Kind {
	case apiAssertStatus:
		want, err := strconv.Atoi(strings.TrimSpace(a.Value))
		if err != nil {
			res.Reason = "断言期望值不是有效状态码：" + a.Value
			return res
		}
		res.Pass = resp.code == want
		if !res.Pass {
			res.Reason = fmt.Sprintf("状态码 %d ≠ 期望 %d", resp.code, want)
		}
	case apiAssertHeader:
		got, ok := findAPIResponseHeader(resp.headers, a.Key)
		if !ok {
			res.Reason = "缺少响应头：" + a.Key
			return res
		}
		applyStringCompare(&res, got, a)
	case apiAssertJSON:
		if resp.truncate {
			res.Reason = "响应被截断，JSON 断言无法可靠评估"
			return res
		}
		if !jsonParsed {
			res.Reason = "响应不是有效 JSON，无法评估 JSON 断言"
			return res
		}
		node, found := jsonPathLookup(parsed, a.Key)
		if a.Op == "exists" {
			res.Pass = found
			if !found {
				res.Reason = "JSON 路径不存在：" + a.Key
			}
			return res
		}
		if !found {
			res.Reason = "JSON 路径不存在：" + a.Key
			return res
		}
		applyStringCompare(&res, jsonValueString(node), a)
	case apiAssertXML:
		if resp.truncate {
			res.Reason = "响应已截断，无法完整解析 XML"
			return res
		}
		got, found := xmlPathLookup(resp.body, a.Key)
		if a.Op == "exists" {
			res.Pass = found
			if !found {
				res.Reason = "XML 路径不存在：" + a.Key
			}
			return res
		}
		if !found {
			res.Reason = "XML 路径不存在：" + a.Key
			return res
		}
		applyStringCompare(&res, got, a)
	default:
		res.Reason = "未知断言类型"
	}
	return res
}

// applyStringCompare 统一 =/!=/contains 比较。
func applyStringCompare(res *apiAssertResult, got string, a apiAssert) {
	switch a.Op {
	case "", "=":
		res.Pass = got == a.Value
		if !res.Pass {
			res.Reason = "值与期望不符"
		}
	case "!=":
		res.Pass = got != a.Value
		if !res.Pass {
			res.Reason = "值等于排除项"
		}
	case "contains":
		res.Pass = strings.Contains(got, a.Value)
		if !res.Pass {
			res.Reason = "未包含期望内容"
		}
	default:
		res.Reason = "未知比较符：" + a.Op
	}
}

func findAPIResponseHeader(headers []apiHeader, key string) (string, bool) {
	for _, h := range headers {
		if strings.EqualFold(strings.TrimSpace(h.key), key) {
			return h.value, true
		}
	}
	return "", false
}

// jsonPathLookup 支持 a.b.c 与 a[0].b 形式。
func jsonPathLookup(root any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return root, true
	}
	cur := root
	i := 0
	for i < len(path) {
		switch path[i] {
		case '.':
			i++
		case '[':
			j := strings.IndexByte(path[i:], ']')
			if j < 0 {
				return nil, false
			}
			idxStr := path[i+1 : i+j]
			idx, err := strconv.Atoi(idxStr)
			if err != nil {
				return nil, false
			}
			arr, ok := cur.([]any)
			if !ok || idx < 0 || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
			i += j + 1
		default:
			j := i
			for j < len(path) && path[j] != '.' && path[j] != '[' {
				j++
			}
			key := path[i:j]
			if key != "" {
				obj, ok := cur.(map[string]any)
				if !ok {
					return nil, false
				}
				v, ok := obj[key]
				if !ok {
					return nil, false
				}
				cur = v
			}
			i = j
		}
	}
	return cur, true
}

func jsonValueString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// encodeAPIAsserts 把断言序列化为 "kind|key|op|value" 列表（持久化用）。
func encodeAPIAsserts(asserts []apiAssert) []string {
	if len(asserts) == 0 {
		return nil
	}
	out := make([]string, 0, len(asserts))
	for _, a := range asserts {
		out = append(out, strings.Join([]string{string(a.Kind), a.Key, a.Op, a.Value}, "|"))
	}
	return out
}

// decodeAPIAsserts 解析 "kind|key|op|value" 列表。
func decodeAPIAsserts(raw []string) []apiAssert {
	var out []apiAssert
	for _, line := range raw {
		parts := strings.SplitN(line, "|", 4)
		if len(parts) < 2 {
			continue
		}
		a := apiAssert{Kind: apiAssertKind(parts[0]), Key: parts[1]}
		if len(parts) > 2 {
			a.Op = parts[2]
		}
		if len(parts) > 3 {
			a.Value = parts[3]
		}
		out = append(out, a)
	}
	return out
}
