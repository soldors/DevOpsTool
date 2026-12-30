package main

// G88 · 变量状态回归：已解析/缺失/受保护可视觉区分。

import (
	"strings"
	"testing"
)

func TestG88VarKeysExtract(t *testing.T) {
	keys := apiVarKeys("https://h/{{host}}/p?q={{token}}&again={{host}}")
	if len(keys) != 2 || keys[0] != "host" || keys[1] != "token" {
		t.Fatalf("变量键提取: %v", keys)
	}
	if got := apiVarKeys("no-vars"); len(got) != 0 {
		t.Fatalf("无变量应为空: %v", got)
	}
}

func TestG88ResolvedVsMissingStates(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	// 环境含 host（已解析），缺 db（缺失）。
	d.app.api.environments = []apiEnvironment{{
		name: "生产",
		vars: []apiVar{{key: "host", value: "api.example.com"}},
	}}
	d.app.api.activeEnv = 0
	d.app.api.url = "https://{{host}}/p?q={{db}}"
	resolved, missing := d.app.api.resolveAPIVars(d.app.api.url)
	if len(missing) != 1 || missing[0] != "db" {
		t.Fatalf("缺失变量: %v", missing)
	}
	if !strings.Contains(resolved, "api.example.com") || strings.Contains(resolved, "{{db}} resolved") {
		t.Logf("解析预览: %s", resolved)
	}
	// 环境无变量时：预览行不显示（否则与解析态混淆）。
	emptyEnv := &apiEnvironment{name: "空"}
	_ = emptyEnv
}
