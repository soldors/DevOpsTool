package main

// V1008 · G1111–G1160 连接资产、原生表单、测试与重开终验。

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestV1008G1111ConnFormFields：表单字段顺序与默认值终验。
func TestV1008G1111ConnFormFields(t *testing.T) {
	c := newConnDialog()
	keys := []string{}
	for _, f := range connFields(c) {
		keys = append(keys, f.key)
	}
	if strings.Join(keys, ",") != "name,driver,host,port,db,cred" {
		t.Fatalf("demo 表单字段顺序 %v", keys)
	}
	c.live = true
	liveKeys := []string{}
	for _, f := range connFields(c) {
		liveKeys = append(liveKeys, f.key)
	}
	if strings.Join(liveKeys, ",") != "name,host,port,db,username,password,driver" {
		t.Fatalf("live 表单字段顺序 %v", liveKeys)
	}
}

// TestV1008G1116Validation：统一校验反馈终验。
func TestV1008G1116Validation(t *testing.T) {
	c := newConnDialog()
	c.live = true
	if got := connDialogValidate(c); got != "请填写连接名称" {
		t.Fatalf("空名称 %q", got)
	}
	c.setField("name", "n")
	c.setField("host", "127.0.0.1")
	c.setField("port", "abc")
	if got := connDialogValidate(c); got != "端口必须在 1-65535 之间" {
		t.Fatalf("非数字端口 %q", got)
	}
	c.setField("port", "5432")
	if got := connDialogValidate(c); got != "" {
		t.Fatalf("默认库可选，空库应通过：%q", got)
	}
	c.setField("db", "orders")
	c.setField("username", "ops")
	c.setField("password", "synthetic")
	if got := connDialogValidate(c); got != "" {
		t.Fatalf("有效表单 %q", got)
	}
}

// TestV1008G1120FormVsTestAttribution：表单编辑 vs 测试结果归属终验。
func TestV1008G1120FormVsTestAttribution(t *testing.T) {
	d, _ := v708Live(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	c := &connDialogState{live: true, name: "n", host: "127.0.0.1", port: port, db: "orders",
		tlsMode: "prefer", username: "ops", password: "synthetic-only"}
	d.conn = c
	d.testLiveConnection(c)
	id := c.testID
	if id == "" {
		t.Fatalf("连接测试未启动: %q", c.tested)
	}
	// 编辑 → 旧结果过期。
	d.connTypeChar('x')
	if c.testID != "" || c.tested != "" {
		t.Fatalf("编辑未过期旧测试 %q/%q", c.testID, c.tested)
	}
	// 迟到终态不覆盖新表单。
	d.onLiveConnectionTest(core.Event{Kind: core.EventConnectTest, ID: string(id), State: string(core.TestSucceeded),
		Payload: &core.TestOutcome{Elapsed: 12 * time.Millisecond, Info: &core.ServerInfo{Permission: core.PermissionReadOnly}}})
	if strings.Contains(c.tested, "连接成功") {
		t.Fatal("过期成功终态被应用")
	}
}
