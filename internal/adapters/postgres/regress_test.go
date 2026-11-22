package postgres

// G45 · PostgreSQL 回归：只读强制、TLS 模式、权限推导、标识符与空对象语义。

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func TestRegressionReadOnlyTargetEnforcesSession(t *testing.T) {
	// 修复前：ReadOnlySession 未置位时只读资产的目标不强制会话只读。
	// 修复后：SessionInitSQL 由 t.ReadOnly 驱动（见 adapter.go RunQuery 补偿路径）。
	cases := []struct {
		timeoutMillis int
		readOnly      bool
		wantCount     int
		wantRO        bool
	}{
		{30000, true, 2, true},   // 超时 + 只读
		{30000, false, 1, false}, // 仅超时
		{0, true, 1, true},       // 仅只读
		{0, false, 0, false},     // 均无
	}
	for i, c := range cases {
		script := SessionInitSQL(c.timeoutMillis, c.readOnly)
		if len(script) != c.wantCount {
			t.Fatalf("用例 %d 语句数: %d ≠ %d (%v)", i, len(script), c.wantCount, script)
		}
		hasRO := false
		for _, sql := range script {
			if strings.Contains(sql, "READ ONLY") {
				hasRO = true
			}
		}
		if hasRO != c.wantRO {
			t.Fatalf("用例 %d 只读语句不符: %v", i, script)
		}
		if c.timeoutMillis > 0 && !strings.Contains(script[0], "statement_timeout") {
			t.Fatalf("用例 %d 缺少超时语句: %v", i, script)
		}
	}
}

func TestRegressionReadOnlyTargetDrivesAdapter(t *testing.T) {
	// 目标声明只读 → 生成的会话初始化必须包含 READ ONLY（RunQuery 补偿路径使用）。
	tgt := core.Target{ReadOnly: true, Host: "127.0.0.1", Port: 5432, Database: "demo", CredentialRef: "c"}
	script := SessionInitSQL(int(core.DefaultQueryTimeout/time.Millisecond), tgt.ReadOnly)
	found := false
	for _, sql := range script {
		if strings.Contains(sql, "READ ONLY") {
			found = true
		}
	}
	if !found {
		t.Fatal("只读目标的会话初始化缺少 READ ONLY")
	}
}

func TestRegressionTLSModeMatrix(t *testing.T) {
	// TLS 模式矩阵回归（disable/prefer/require/verify-full）。
	cases := []struct {
		mode    string
		wantTLS bool
		verify  bool
	}{
		{core.TLSDisable, false, false},
		{"", true, false}, // 缺省 prefer
		{core.TLSRequire, true, false},
		{core.TLSVerifyFull, true, true},
	}
	for _, c := range cases {
		tgt := core.Target{Host: "h", Port: 5432, Database: "d", TLSMode: c.mode}
		dsn, err := BuildConnURL(tgt, core.Secrets{"username": "u"})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := parseConfig(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if (cfg.TLSConfig != nil) != c.wantTLS {
			t.Fatalf("模式 %q TLS 存在性: %v", c.mode, cfg.TLSConfig != nil)
		}
		if c.wantTLS && cfg.TLSConfig.InsecureSkipVerify != !c.verify {
			t.Fatalf("模式 %q 校验语义: skip=%v", c.mode, cfg.TLSConfig.InsecureSkipVerify)
		}
	}
}

func TestRegressionChineseIdentifiersAndEmptyObjects(t *testing.T) {
	// 中文/带点标识符引用（对象树与过滤查询使用）。
	if QuoteIdentifier("生产库.表名") != `"生产库.表名"` {
		t.Fatal("中文带点标识符引用错误")
	}
	if QuoteQualified("public", `服务"器`) != `"public"."服务""器"` {
		t.Fatal("内嵌引号翻倍错误")
	}
	// 权限推导回归：会话只读/角色只读/恢复中 → read-only；超管/CREATE → read-write。
	ro := true
	super := true
	cases := []struct {
		row  serverInfoRow
		want core.PermissionState
	}{
		{serverInfoRow{SessionRO: "on"}, core.PermissionReadOnly},
		{serverInfoRow{RoleReadOnly: &ro}, core.PermissionReadOnly},
		{serverInfoRow{InRecovery: true}, core.PermissionReadOnly},
		{serverInfoRow{RoleSuper: &super}, core.PermissionReadWrite},
		{serverInfoRow{CanCreate: true}, core.PermissionReadWrite},
		{serverInfoRow{}, core.PermissionUnknown},
	}
	for i, c := range cases {
		if got := effectivePermission(c.row); got != c.want {
			t.Fatalf("权限用例 %d: %s ≠ %s", i, got, c.want)
		}
	}
	// 写入拒绝错误码映射回归（25006/42501）。
	pgErr := pgError("25006", "cannot execute INSERT in a read-only transaction")
	if got := classify(pgErr, "postgres.run", nil); got.Kind != core.ErrPermission {
		t.Fatalf("25006 应 permission: %s", got.Kind)
	}
	pgErr42501 := pgError("42501", "permission denied for table servers")
	if got := classify(pgErr42501, "postgres.run", nil); got.Kind != core.ErrPermission {
		t.Fatalf("42501 应 permission: %s", got.Kind)
	}
}

func parseConfig(dsn string) (*pgconn.Config, error) {
	return pgconn.ParseConfig(dsn)
}

func pgError(code, message string) *pgconn.PgError {
	return &pgconn.PgError{Code: code, Message: message, Severity: "ERROR"}
}
