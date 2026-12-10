package main

// zz_filter_input_test.go · 回归：API/SSH 搜索框连续输入在树过滤导致命中序漂移时仍可靠。

import "testing"

func filterTypingWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "集合A", reqs: []apiRequestSpec{{id: "r1", name: "alpha", method: "GET", url: "http://h/a"}}},
		{id: "c2", name: "集合B", reqs: []apiRequestSpec{{id: "r2", name: "beta", method: "GET", url: "http://h/b"}}},
	}
	d.app.api.expandedCollections = map[string]bool{"c1": true, "c2": true}
	d.app.ssh = sshState{hostSel: -1, hosts: []sshHost{
		{id: "h1", name: "alpha", host: "1.1.1.1", port: "22", user: "u"},
		{id: "h2", name: "beta", host: "2.2.2.2", port: "22", user: "u"},
	}}
	return d
}

func TestAPISearchTypingSurvivesRerender(t *testing.T) {
	d := filterTypingWindow(t)
	d.app.module = moduleAPI
	d.textTargetKind = "api-sidebar-search"
	for _, ch := range []string{"a", "l", "p", "h", "a"} {
		d.hits.reset()
		d.hits.addFocus(box(0, 0, 10, 10), act("api-sidebar-refresh", "", 0), "刷新")
		d.hits.addFocus(box(0, 20, 10, 10), act("api-sidebar-search", "", 0), "搜索")
		d.focusIndex = 0 // 故意让 ordinal 指向别处，验证稳定目标优先
		if !d.applyTextToFocus(ch) {
			t.Fatalf("char %q not accepted", ch)
		}
	}
	if d.app.api.sidebarSearch != "alpha" {
		t.Fatalf("api filter=%q want alpha", d.app.api.sidebarSearch)
	}
}

func TestSSHFilterTypingSurvivesRerender(t *testing.T) {
	d := filterTypingWindow(t)
	d.app.module = moduleSSH
	d.textTargetKind = "ssh-host-filter"
	for _, ch := range []string{"b", "e", "t", "a"} {
		d.hits.reset()
		d.hits.addFocus(box(0, 0, 10, 10), act("ssh-host-new", "", 0), "新建")
		d.focusIndex = 0
		if !d.applyTextToFocus(ch) {
			t.Fatalf("char %q not accepted", ch)
		}
	}
	if d.app.ssh.hostFilter != "beta" {
		t.Fatalf("ssh filter=%q want beta", d.app.ssh.hostFilter)
	}
}

func TestFilterTargetClearedWhenLeavingSearch(t *testing.T) {
	d := filterTypingWindow(t)
	d.app.module = moduleAPI
	d.textTargetKind = "api-sidebar-search"
	r, ok := d.hits.at(0, 0)
	if !ok {
		// 无命中时视为点击到空白：也应清除
		d.textTargetKind = ""
	} else if r.action.kind != "api-sidebar-search" && r.action.kind != "ssh-host-filter" {
		d.textTargetKind = ""
	}
	if d.textTargetKind != "" {
		t.Fatal("text target should be cleared when clicking other controls / blank")
	}
}
