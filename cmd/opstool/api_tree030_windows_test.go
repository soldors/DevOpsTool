package main

import (
	"reflect"
	"testing"
)

// 先序平铺嵌套对象与数组；容器 end 指向子树后的第一个节点，叶子 end 为 i+1。
func TestAPIJSONTreeNestedPreorder(t *testing.T) {
	raw := `{
		"name": "alpha",
		"items": [10, {"ok": true, "nil": null}],
		"empty": {}
	}`
	want := []apiJSONNode{
		{depth: 0, key: "", value: "{", end: 8},
		{depth: 1, key: "name", value: `"alpha"`, end: 2},
		{depth: 1, key: "items", value: "[", end: 7},
		{depth: 2, key: "0", value: "10", end: 4},
		{depth: 2, key: "1", value: "{", end: 7},
		{depth: 3, key: "ok", value: "true", end: 6},
		{depth: 3, key: "nil", value: "null", end: 7},
		{depth: 1, key: "empty", value: "{", end: 8},
	}
	got, err := parseAPIJSONTree(raw)
	if err != nil {
		t.Fatalf("parseAPIJSONTree(%q) error: %v", raw, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tree mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// 重复属性全部保留，并严格维持源文本中的出现顺序。
func TestAPIJSONTreeDuplicateKeysPreserveOrder(t *testing.T) {
	raw := `{"dup":1,"other":2,"dup":3,"dup":{"x":4}}`
	want := []apiJSONNode{
		{depth: 0, key: "", value: "{", end: 6},
		{depth: 1, key: "dup", value: "1", end: 2},
		{depth: 1, key: "other", value: "2", end: 3},
		{depth: 1, key: "dup", value: "3", end: 4},
		{depth: 1, key: "dup", value: "{", end: 6},
		{depth: 2, key: "x", value: "4", end: 6},
	}
	got, err := parseAPIJSONTree(raw)
	if err != nil {
		t.Fatalf("parseAPIJSONTree(%q) error: %v", raw, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tree mismatch:\n got: %+v\nwant: %+v", got, want)
	}
	var keys []string
	for _, node := range got {
		if node.depth == 1 {
			keys = append(keys, node.key)
		}
	}
	if wantKeys := []string{"dup", "other", "dup", "dup"}; !reflect.DeepEqual(keys, wantKeys) {
		t.Fatalf("depth-1 keys=%v want %v", keys, wantKeys)
	}
}

// 大整数与各类数字均保留原始字面量，不转换成 float64 或被规范化。
func TestAPIJSONTreeNumbersKeepLiteral(t *testing.T) {
	raw := `{"big":123456789012345678901234567890,"huge":9007199254740993,"neg":-42,"decimal":1.50e+03,"zero":0}`
	want := []apiJSONNode{
		{depth: 0, key: "", value: "{", end: 6},
		{depth: 1, key: "big", value: "123456789012345678901234567890", end: 2},
		{depth: 1, key: "huge", value: "9007199254740993", end: 3},
		{depth: 1, key: "neg", value: "-42", end: 4},
		{depth: 1, key: "decimal", value: "1.50e+03", end: 5},
		{depth: 1, key: "zero", value: "0", end: 6},
	}
	got, err := parseAPIJSONTree(raw)
	if err != nil {
		t.Fatalf("parseAPIJSONTree(%q) error: %v", raw, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tree mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// 数组根节点的 key 为空，子项 key 为十进制下标字符串。
func TestAPIJSONTreeArrayRoot(t *testing.T) {
	raw := `[7,{"k":8},[]]`
	want := []apiJSONNode{
		{depth: 0, key: "", value: "[", end: 5},
		{depth: 1, key: "0", value: "7", end: 2},
		{depth: 1, key: "1", value: "{", end: 4},
		{depth: 2, key: "k", value: "8", end: 4},
		{depth: 1, key: "2", value: "[", end: 5},
	}
	got, err := parseAPIJSONTree(raw)
	if err != nil {
		t.Fatalf("parseAPIJSONTree(%q) error: %v", raw, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tree mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

// 非法 JSON 返回错误。
func TestAPIJSONTreeRejectsInvalidJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "whitespace", raw: "  \n\t "},
		{name: "unclosed", raw: `{"a":1`},
		{name: "trailing comma", raw: `{"a":1,}`},
		{name: "missing value", raw: `{"a":}`},
		{name: "missing colon", raw: `{"a" 1}`},
		{name: "plain text", raw: `not json`},
		{name: "bad literal", raw: `{"a":tru}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseAPIJSONTree(tc.raw); err == nil {
				t.Fatalf("parseAPIJSONTree(%q) succeeded, want error", tc.raw)
			}
		})
	}
}

// 多个顶层 JSON 值或根值后存在多余内容时必须返回错误。
func TestAPIJSONTreeRejectsMultipleRoots(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{name: "two objects", raw: `{"a":1}{"b":2}`},
		{name: "object then array", raw: `{} []`},
		{name: "two arrays", raw: `[1] [2]`},
		{name: "trailing junk", raw: `{"a":1} trailing`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseAPIJSONTree(tc.raw); err == nil {
				t.Fatalf("parseAPIJSONTree(%q) succeeded, want error", tc.raw)
			}
		})
	}
}
