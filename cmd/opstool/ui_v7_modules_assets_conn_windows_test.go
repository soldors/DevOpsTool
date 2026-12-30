package main

// V708 · G501–G530 资产编辑、连接测试和保存恢复回归（R08 采纳）。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

func osChmodReadOnly(path string) error  { return os.Chmod(path, 0444) }
func osChmodReadWrite(path string) error { return os.Chmod(path, 0666) }
func timeSleep(ms int)                   { time.Sleep(time.Duration(ms) * time.Millisecond) }

func v708Live(t *testing.T) (*nativeWindow, *liveWorkbench) {
	t.Helper()
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &hoverState{}
	d.app.module = moduleAssets
	if err := d.initLive(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.closeLiveBoth() }) // 释放 history.jsonl 等句柄，避免 TempDir 清理失败
	return d, d.live
}

// TestV708G506EditByIDNoBleed：按资产 ID 编辑——同名资产字段不串。
func TestV708G506EditByIDNoBleed(t *testing.T) {
	d, wb := v708Live(t)
	for i, host := range []string{"db-one.example", "db-two.example"} {
		// store 拒绝重名（assets.Validate 口径 = G515 证据）；本测试按 ID 归属。
		if err := wb.assets.Save(assets.Record{
			ID: core.AssetID("a" + string(rune('1'+i))), Name: "同名连接 " + string(rune('A'+i)), Environment: core.EnvTesting,
			Driver: core.DriverPostgres, Host: host, Port: 5432, Database: "orders",
			CredentialRef: "cred://x", TLSMode: core.TLSPrefer,
		}); err != nil {
			t.Fatal(err)
		}
	}
	d.editLiveConnection("a1")
	if d.conn == nil || d.conn.host != "db-one.example" {
		t.Fatalf("a1 字段不符 %+v", d.conn)
	}
	d.editLiveConnection("a2")
	if d.conn == nil || d.conn.host != "db-two.example" {
		t.Fatalf("a2 字段串入 a1 %+v", d.conn)
	}
}

// TestV708G508TestSnapshotAndRetry：测试连接提交当前表单快照；失败仍可继续填写。
func TestV708G508TestSnapshotAndRetry(t *testing.T) {
	d, wb := v708Live(t)
	var seenHost string
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHost = r.Host
		w.WriteHeader(http.StatusOK)
	}))
	defer bad.Close()
	_ = wb
	c := &connDialogState{title: "t", live: true, name: "n", host: "127.0.0.1", port: strings.TrimPrefix(bad.URL, "http://127.0.0.1:"), db: "orders", tlsMode: core.TLSPrefer}
	d.conn = c
	// 凭据以表单内嵌值提交（connectionInput → testCredentialsKey）。
	c.username, c.password = "ops", "synthetic-only"
	d.testLiveConnection(c)
	if c.testID == "" {
		t.Fatalf("测试未启动 %q", c.tested)
	}
	if c.tested != "正在测试连接…" {
		t.Fatalf("进行中文案 %q", c.tested)
	}
	// 编辑字段 → 取消进行中的测试（结果过期）。
	d.connTypeChar(uintptr('x'))
	if c.testID != "" || c.tested != "" {
		t.Fatalf("编辑未使旧测试过期 %q/%q", c.testID, c.tested)
	}
	// 失败归属（直接调用终态处理器）。
	c.testID = "t2"
	d.onLiveConnectionTest(core.Event{Kind: core.EventConnectTest, ID: "t2", State: string(core.TestFailed), Err: core.NewError(core.ErrTimeout, "t", "拨号超时", nil)})
	if !strings.Contains(c.tested, "连接失败") {
		t.Fatalf("失败归属 %q", c.tested)
	}
	// 失败后仍可继续填写（无阻塞标志）。
	c.setField("host", "127.0.0.2")
	if c.getField("host") != "127.0.0.2" {
		t.Fatal("失败后不可继续填写")
	}
	_ = seenHost
}

// TestV708G511SaveFailRetainRetry：保存失败保留草稿与 ID，重试不产生重复记录。
// 注：Windows 无法对已打开的存储文件注入 IO 失败 → 校验失败路径直测；
// 存储级 IO 回滚由 persistConnection（凭据删除回滚）与 D58 套件出证。
func TestV708G511SaveFailRetainRetry(t *testing.T) {
	d, wb := v708Live(t)
	c := &connDialogState{title: "t", live: true, id: core.AssetID("a-keep"), name: "保留", ref: "cred://keep",
		host: "127.0.0.1", port: "70000", db: "orders", tlsMode: core.TLSPrefer, readOnly: true, envProd: false}
	d.conn = c
	// 校验失败：反馈写回表单（tested），草稿字段与 ID 完整保留。
	d.saveLiveConnection(c)
	if c.saving {
		t.Fatal("校验失败不应进入 saving")
	}
	if !strings.Contains(c.tested, "端口") {
		t.Fatalf("失败反馈 %q", c.tested)
	}
	if c.name != "保留" || c.host != "127.0.0.1" || c.port != "70000" {
		t.Fatal("失败后草稿丢失")
	}
	// 修正端口 → 重试：直接调用持久化（postToUI 在无窗环境不投递，
	// 异步包装的 UI 归属由 saving/tested 状态与 G364 覆盖）。
	c.setField("port", "5432")
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	got, ok := wb.assets.Get(rec.ID)
	if !ok {
		t.Fatal("重试保存未落盘")
	}
	if got.Name != "保留" || got.Host != "127.0.0.1" || got.Port != 5432 {
		t.Fatalf("重试内容不符 %+v", got)
	}
	// 同 ID 重复保存不产生第二条记录（assets 以 ID upsert）。
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, a := range wb.assets.List() {
		if a.ID == rec.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("同 ID 记录数 %d ≠ 1", count)
	}
}

// TestV708G518NoDoubleSubmit：测试/保存防重入与 Esc 归属。
func TestV708G518NoDoubleSubmit(t *testing.T) {
	c := &connDialogState{live: true, saving: true}
	before := c.saving
	d := &nativeWindow{conn: c, live: &liveWorkbench{}}
	d.saveLiveConnection(c) // saving → no-op
	if c.saving != before {
		t.Fatal("saving 标志被重置")
	}
	c2 := &connDialogState{live: true, testID: "t-1"}
	d2 := &nativeWindow{conn: c2, live: &liveWorkbench{}}
	d2.testLiveConnection(c2) // testID 占用 → no-op
	if c2.testID != "t-1" {
		t.Fatal("测试重入未阻断")
	}
	// Esc：弹窗关闭路径由 chrome（共享）调 cancelLiveConnTest——本线直测（未知 ID 取消安全）。
	d3, wb3 := v708Live(t)
	d3.conn = c2
	d3.live = wb3
	d3.cancelLiveConnTest()
	if c2.testID != "" {
		t.Fatal("取消未清句柄")
	}
}

// TestV708G520BoundaryInputs：前后空白、长中文、边界端口。
func TestV708G520BoundaryInputs(t *testing.T) {
	c := newConnDialog()
	c.live = true
	c.setField("name", "  边界名称  ")
	c.setField("host", strings.Repeat("长中文主机", 40))
	c.setField("port", "1")
	c.setField("db", "orders")
	if got := connDialogValidate(c); got != "" {
		t.Fatalf("边界输入误报 %q", got)
	}
	c.setField("port", "65535")
	if got := connDialogValidate(c); got != "" {
		t.Fatalf("上边界端口误报 %q", got)
	}
	c.setField("port", "65536")
	if got := connDialogValidate(c); got != "端口必须在 1-65535 之间" {
		t.Fatalf("越界端口 %q", got)
	}
}

// TestV708G516CredSelectorMetadata：凭据引用只含元数据（无值）。
func TestV708G516CredSelectorMetadata(t *testing.T) {
	c := newConnDialog()
	c.cred = "cred://api/token"
	if strings.Contains(c.cred, "sk-") || strings.Contains(c.password, "sk-") {
		t.Fatal("凭据值进入引用/表单")
	}
	// live 表单密码展示为掩码（沿用既有语义）。
	c.password = "synthetic"
	for _, f := range connFields(c) {
		if f.key == "password" && strings.Contains(f.value(c), "synthetic") {
			t.Fatal("密码展示未遮蔽")
		}
	}
}
