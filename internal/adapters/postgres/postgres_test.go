package postgres

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func secrets() core.Secrets {
	return core.Secrets{"username": "reader", "password": "pw-3247-秘密"}
}

func TestBuildConnURL(t *testing.T) {
	tgt := core.Target{Host: "db.example.com", Port: 5432, Database: "demo", TLSMode: core.TLSRequire}
	dsn, err := BuildConnURL(tgt, secrets())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"postgres://", "db.example.com:5432", "reader:", "/demo?", "sslmode=require", "application_name=OpsTool"} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("URL 缺少 %s: %s", want, dsn)
		}
	}
	// 密码应被转义进 userinfo，不出现裸露明文问题由 ParseConfig 验证。
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig 失败: %v", err)
	}
	if cfg.User != "reader" || cfg.Password != "pw-3247-秘密" {
		t.Fatalf("凭据未正确还原: user=%s", cfg.User)
	}
	if cfg.TLSConfig == nil {
		t.Fatal("require 模式应启用 TLS")
	}
}

func TestBuildConnURLValidation(t *testing.T) {
	base := core.Target{Host: "h", Port: 5432, Database: "d"}
	cases := []struct {
		mutate func(*core.Target)
		secs   core.Secrets
		kind   core.ErrorKind
	}{
		{func(t *core.Target) { t.Host = "" }, secrets(), core.ErrInvalid},
		{func(t *core.Target) { t.Port = 0 }, secrets(), core.ErrInvalid},
		// v4：默认库可留空，连接服务器默认库 postgres。
		{func(t *core.Target) {}, core.Secrets{}, core.ErrInvalid}, // 缺用户名
	}
	for i, c := range cases {
		tgt := base
		c.mutate(&tgt)
		_, err := BuildConnURL(tgt, c.secs)
		if !core.IsKind(err, c.kind) {
			t.Fatalf("用例 %d 应返回 %s: %v", i, c.kind, err)
		}
	}
	// v4：空默认库不产生非法连接参数，落到 postgres。
	if dsn, err := BuildConnURL(core.Target{Host: "h", Port: 5432}, secrets()); err != nil || !strings.Contains(dsn, "/postgres") {
		t.Fatalf("空默认库应回退 postgres: %v %q", err, dsn)
	}
	// 显式 ConnectUser 优先。
	tgt := base
	tgt.ConnectUser = "explicit-user"
	dsn, err := BuildConnURL(tgt, core.Secrets{"username": "from-cred"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgconn.ParseConfig(dsn)
	if cfg.User != "explicit-user" {
		t.Fatalf("ConnectUser 未生效: %s", cfg.User)
	}
}

func TestNormalTLSMode(t *testing.T) {
	for _, m := range []string{"", "prefer", "unknown"} {
		if got := core.NormalTLSMode(m); got != core.TLSPrefer {
			t.Fatalf("%q 应归一为 prefer: %s", m, got)
		}
	}
	if core.NormalTLSMode(core.TLSDisable) != core.TLSDisable ||
		core.NormalTLSMode(core.TLSRequire) != core.TLSRequire ||
		core.NormalTLSMode(core.TLSVerifyFull) != core.TLSVerifyFull {
		t.Fatal("显式模式应保留")
	}
	// verify-full 不允许跳过证书校验。
	tgt := core.Target{Host: "h", Port: 5432, Database: "d", TLSMode: core.TLSVerifyFull}
	dsn, _ := BuildConnURL(tgt, secrets())
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLSConfig == nil || cfg.TLSConfig.InsecureSkipVerify {
		t.Fatal("verify-full 应校验证书")
	}
	// disable 模式不应有 TLS。
	tgt.TLSMode = core.TLSDisable
	dsn, _ = BuildConnURL(tgt, secrets())
	cfg, _ = pgconn.ParseConfig(dsn)
	if cfg.TLSConfig != nil {
		t.Fatal("disable 应无 TLS")
	}
}

func TestPostgresObjectDetail(t *testing.T) {
	for _, code := range []string{"42P01", "42703"} {
		got := classify(&pgconn.PgError{Code: code, Message: "missing bad_key private123"}, "postgres.run", core.Secrets{"password": "private123"})
		if !strings.Contains(got.Message, "bad_key") || strings.Contains(got.Message, "private123") {
			t.Fatal(got)
		}
	}
}

func TestClassifyServerErrors(t *testing.T) {
	cases := []struct {
		code string
		kind core.ErrorKind
		note string
	}{
		{"28P01", core.ErrAuth, "口令错误"},
		{"28000", core.ErrAuth, "认证规格无效"},
		{"42501", core.ErrPermission, "权限不足（只读拒绝写入）"},
		{"3D000", core.ErrNotFound, "库不存在"},
		{"42P01", core.ErrNotFound, "对象不存在或预览失效"},
		{"42703", core.ErrInvalid, "预览列失效"},
		{"57014", core.ErrCanceled, "语句取消/statement_timeout"},
	}
	for _, c := range cases {
		err := &pgconn.PgError{Code: c.code, Message: "msg", Severity: "ERROR"}
		got := classify(err, "postgres.run", secrets())
		if got.Kind != c.kind {
			t.Fatalf("%s(%s) 应为 %s: %s", c.code, c.note, c.kind, got.Kind)
		}
	}
}

func TestClassifyContextAndTLS(t *testing.T) {
	if got := classify(errors.New("x509: certificate signed by unknown authority"), "op", nil); got.Kind != core.ErrTLS {
		t.Fatalf("证书错误应分类 TLS: %s", got.Kind)
	}
	if got := classify(errors.New("dial tcp 127.0.0.1:5432: connectex: No connection could be made"), "op", nil); got.Kind != core.ErrAddress {
		t.Fatalf("网络错误应分类 address: %s", got.Kind)
	}
}

func TestClassifyScrubsSecrets(t *testing.T) {
	err := &pgconn.PgError{Code: "XX000", Message: "failed with pw-3247-秘密", Severity: "FATAL"}
	got := classify(err, "postgres.run", secrets())
	if strings.Contains(got.Message, "pw-3247-秘密") {
		t.Fatalf("消息未脱敏: %s", got.Message)
	}
}

func TestEffectivePermission(t *testing.T) {
	super := true
	cases := []struct {
		row  serverInfoRow
		want core.PermissionState
		note string
	}{
		{serverInfoRow{SessionRO: "on"}, core.PermissionReadOnly, "会话只读"},
		{serverInfoRow{InRecovery: true}, core.PermissionReadOnly, "恢复中副本"},
		{serverInfoRow{RoleSuper: &super}, core.PermissionReadWrite, "超级用户"},
		{serverInfoRow{CanCreate: true}, core.PermissionReadWrite, "库 CREATE 权限"},
		{serverInfoRow{}, core.PermissionUnknown, "未枚举表级权限"},
	}
	for _, c := range cases {
		if got := effectivePermission(c.row); got != c.want {
			t.Fatalf("%s: got %s want %s", c.note, got, c.want)
		}
	}
}

func TestCellFormatting(t *testing.T) {
	// NULL 与空串区分。
	if cell := cellFrom(nil, "text"); cell.Value != nil || cell.Text != "" {
		t.Fatalf("NULL 单元错误: %+v", cell)
	}
	if cell := cellFrom("", "text"); cell.Value == nil || cell.Text != "" {
		t.Fatalf("空串单元错误: %+v", cell)
	}
	if cell := cellFrom(int32(42), "int4"); cell.Text != "42" {
		t.Fatalf("整数格式化错误: %+v", cell)
	}
	if cell := cellFrom(true, "bool"); cell.Text != "true" {
		t.Fatalf("布尔格式化错误: %+v", cell)
	}
	if cell := cellFrom([]byte("字节"), "bytea"); cell.Text != "字节" {
		t.Fatalf("字节格式化错误: %+v", cell)
	}
}

func TestCellFormattingPreservesTimestamptzInstant(t *testing.T) {
	offset := time.FixedZone("UTC+08", 8*60*60)
	stamp := time.Date(2024, 1, 1, 7, 30, 0, 123456000, offset)
	cases := []struct {
		typeName string
		value    time.Time
		want     string
	}{
		{"timestamptz", stamp, "2023-12-31T23:30:00.123456Z"},
		{"timestamp", stamp, "2024-01-01 07:30:00.123456"},
		{"date", time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), "2024-01-01 00:00:00"},
	}
	for _, tc := range cases {
		t.Run(tc.typeName, func(t *testing.T) {
			cell := cellFrom(tc.value, tc.typeName)
			if cell.Value != tc.value || cell.Text != tc.want {
				t.Fatalf("cell = %+v, want original value and text %q", cell, tc.want)
			}
		})
	}
}
