package oracle

// live_regression_test.go · Oracle 第一批真库回归（默认 Skip）。
//
// 启用方式：
//
//	OPSTOOL_ORACLE_LIVE=1
//	OPSTOOL_ORACLE_HOST=127.0.0.1  OPSTOOL_ORACLE_PORT=1521
//	OPSTOOL_ORACLE_USER=scott       OPSTOOL_ORACLE_PASSWORD=***
//	OPSTOOL_ORACLE_SERVICE=ORCLPDB1（或 OPSTOOL_ORACLE_SID=ORCL 配合 OPSTOOL_ORACLE_MODE=sid）
//	可选：OPSTOOL_ORACLE_SCHEMA=SCOTT（验证 withOracleSchema 切 Schema）
//	可选：OPSTOOL_ORACLE_WRITE_USER / OPSTOOL_ORACLE_WRITE_PASSWORD（安全更新门禁用）
//
// 未设置 OPSTOOL_ORACLE_LIVE=1 时全部 Skip，不影响常规 go test。

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func envOrOracle(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// liveOracleIdentity 组装只读目标；缺关键变量时 Skip。
func liveOracleIdentity(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	if os.Getenv("OPSTOOL_ORACLE_LIVE") != "1" {
		t.Skip("set OPSTOOL_ORACLE_LIVE=1 and OPSTOOL_ORACLE_HOST/USER/PASSWORD/SERVICE to run Oracle live regression")
	}
	host := strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_HOST"))
	user := strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_USER"))
	service := strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_SERVICE"))
	mode := strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_MODE"))
	if host == "" || user == "" || service == "" {
		t.Skip("OPSTOOL_ORACLE_HOST/USER/SERVICE are required")
	}
	port, _ := strconv.Atoi(envOrOracle("OPSTOOL_ORACLE_PORT", "1521"))
	target := core.Target{
		AssetID: "live-oracle", Driver: core.DriverOracle, Host: host, Port: port,
		Database: service, ConnectUser: user, ReadOnly: true,
		Schema:  strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_SCHEMA")),
		TLSMode: mode,
	}
	secrets := core.Secrets{
		"username": user,
		"password": os.Getenv("OPSTOOL_ORACLE_PASSWORD"),
	}
	return target, secrets
}

// liveOracleWriter 返回可写目标（安全更新门禁用）；未配置时 Skip。
func liveOracleWriter(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	target, secrets := liveOracleIdentity(t)
	user := strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_WRITE_USER"))
	if user == "" {
		t.Skip("set OPSTOOL_ORACLE_WRITE_USER/PASSWORD (a writable identity) to run safe-update gating")
	}
	target.ReadOnly = false
	target.ConnectUser = user
	secrets["username"] = user
	secrets["password"] = os.Getenv("OPSTOOL_ORACLE_WRITE_PASSWORD")
	return target, secrets
}

// liveOracleAdapter 用显式 *sql.DB 驱动适配器，便于断言 db.Stats().InUse 归零。
func liveOracleAdapter(t *testing.T, target core.Target, secrets core.Secrets) (*Adapter, *sql.DB) {
	t.Helper()
	url, err := BuildURL(target, secrets)
	if err != nil {
		t.Fatalf("BuildURL: %v", err)
	}
	db, err := sql.Open(driverName, url)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	db.SetMaxOpenConns(8)
	a := New()
	a.openDB = func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }
	t.Cleanup(func() { _ = db.Close() })
	return a, db
}

// TestLiveOracleReadOnlyAndCatalog 覆盖只读拦截、目录分页与切 Schema 后连接复用。
func TestLiveOracleReadOnlyAndCatalog(t *testing.T) {
	target, secrets := liveOracleIdentity(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a, db := liveOracleAdapter(t, target, secrets)
	defer a.CloseAll()

	// 只读会话必须拦截写语句。
	if _, err := a.RunQuery(ctx, target, secrets, "UPDATE DUAL SET DUMMY='X'", 10); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("write must be rejected as ErrPermission, got %v", err)
	}

	version, err := a.RunQuery(ctx, target, secrets, "SELECT BANNER FROM V$VERSION WHERE ROWNUM = 1", 10)
	if err != nil {
		// V$VERSION 可能无权限；退化到 USER 与环境记录。
		version, err = a.RunQuery(ctx, target, secrets, "SELECT USER FROM DUAL", 10)
		if err != nil {
			t.Fatalf("identity query: %v", err)
		}
		t.Logf("Oracle login user=%s (V$VERSION not readable)", version.Rows[0][0].Text)
	} else if len(version.Rows) > 0 {
		t.Logf("Oracle version=%s", version.Rows[0][0].Text)
	}

	// 目录分页。
	page := core.Paging{Limit: 2}
	dbs, _, err := a.Databases(ctx, target, secrets, page)
	if err != nil {
		t.Fatalf("Databases: %v", err)
	}
	if len(dbs) > 2 {
		t.Fatalf("Databases ignored page limit: %d", len(dbs))
	}
	schemas, _, err := a.Schemas(ctx, target, secrets, target.Database, page)
	if err != nil {
		t.Fatalf("Schemas: %v", err)
	}
	if len(schemas) > 2 {
		t.Fatalf("Schemas ignored page limit: %d", len(schemas))
	}
	schema := strings.TrimSpace(target.Schema)
	if schema == "" && len(schemas) > 0 {
		schema = schemas[0].Name
	}
	relations, _, err := a.Relations(ctx, target, secrets, target.Database, schema, core.Paging{Limit: 50})
	if err != nil {
		t.Fatalf("Relations: %v", err)
	}
	if len(relations) == 0 {
		t.Skip("no visible relation for the configured schema; catalog paging partial check only")
	}
	table := relations[0].Name
	columns, _, err := a.Columns(ctx, target, secrets, target.Database, schema, table, core.Paging{Limit: 2})
	if err != nil {
		t.Fatalf("Columns(%s.%s): %v", schema, table, err)
	}
	if len(columns) > 2 {
		t.Fatalf("Columns ignored page limit: %d", len(columns))
	}

	// 切 Schema 后连接复用：同一切换连续执行两次，连接数不增长。
	if schema != "" {
		schemaTarget := target
		schemaTarget.Schema = schema
		for i := 0; i < 2; i++ {
			if _, err := a.RunQuery(ctx, schemaTarget, secrets, "SELECT COUNT(1) FROM USER_TABLES", 10); err != nil {
				t.Fatalf("schema switch round %d: %v", i, err)
			}
		}
		if inUse := db.Stats().InUse; inUse != 0 {
			t.Fatalf("schema switch leaked %d connections", inUse)
		}
	}
	t.Logf("catalog paging ok: dbs=%d schemas=%d relations=%d columns(%s)=%d inUse=%d",
		len(dbs), len(schemas), len(relations), table, len(columns), db.Stats().InUse)
}

// TestLiveOracleCancelAndTimeout 覆盖查询取消与超时分类。
func TestLiveOracleCancelAndTimeout(t *testing.T) {
	target, secrets := liveOracleIdentity(t)
	a, db := liveOracleAdapter(t, target, secrets)
	defer a.CloseAll()

	cancelCtx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	slow := "BEGIN DBMS_LOCK.SLEEP(10); END;"
	if _, err := a.RunQuery(cancelCtx, target, secrets, slow, 10); err == nil {
		t.Fatal("expected cancellation error")
	} else if !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("cancel must map to ErrCanceled/ErrTimeout, got %v: %v", core.KindOf(err), err)
	}

	timeoutCtx, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	if _, err := a.RunQuery(timeoutCtx, target, secrets, slow, 10); !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("deadline must map to ErrTimeout, got %v: %v", core.KindOf(err), err)
	}
	if inUse := db.Stats().InUse; inUse != 0 {
		t.Fatalf("pool still holds %d connections after cancel/timeout", inUse)
	}
}

// TestLiveOracleSafeUpdateGates 覆盖三条安全更新门禁（提交 / 行数不一致回滚 / 行锁阻塞超时）。
func TestLiveOracleSafeUpdateGates(t *testing.T) {
	target, secrets := liveOracleWriter(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	a, db := liveOracleAdapter(t, target, secrets)
	defer a.CloseAll()

	table := strings.ToUpper(envOrOracle("OPSTOOL_ORACLE_SAFE_TABLE", "OPSTOOL_SAFE_UPDATE"))
	q := func(ident string) string { return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"` }
	qualified := q(table)
	if schema := strings.TrimSpace(target.Schema); schema != "" {
		qualified = q(schema) + "." + q(table)
	}
	setup := []string{
		"BEGIN EXECUTE IMMEDIATE 'DROP TABLE " + qualified + "'; EXCEPTION WHEN OTHERS THEN NULL; END;",
		"CREATE TABLE " + qualified + " (id NUMBER PRIMARY KEY, v VARCHAR2(32))",
		"INSERT INTO " + qualified + " VALUES (1,'a')",
		"INSERT INTO " + qualified + " VALUES (2,'b')",
	}
	for _, s := range setup {
		if _, err := a.RunQuery(ctx, target, secrets, s, 10); err != nil {
			t.Fatalf("fixture %q: %v", s, err)
		}
	}
	t.Cleanup(func() {
		cleanCtx, cc := context.WithTimeout(context.Background(), 30*time.Second)
		defer cc()
		_, _ = a.RunQuery(cleanCtx, target, secrets,
			"BEGIN EXECUTE IMMEDIATE 'DROP TABLE "+qualified+"'; EXCEPTION WHEN OTHERS THEN NULL; END;", 10)
	})

	readV := func(id int) string {
		t.Helper()
		snap, err := a.RunQuery(ctx, target, secrets,
			"SELECT v FROM "+qualified+" WHERE id="+strconv.Itoa(id), 10)
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		if len(snap.Rows) == 0 || len(snap.Rows[0]) == 0 {
			return ""
		}
		return snap.Rows[0][0].Text
	}

	// ① 行数一致 → 提交。
	if n, err := a.ExecSafeUpdateTx(ctx, target, secrets,
		"UPDATE "+qualified+" SET v='ok1' WHERE id=1", 1); err != nil || n != 1 {
		t.Fatalf("gate1 commit: n=%d err=%v", n, err)
	}
	if got := readV(1); got != "ok1" {
		t.Fatalf("gate1 not persisted, read=%q", got)
	}

	// ② 行数不一致 → 回滚。
	if n, err := a.ExecSafeUpdateTx(ctx, target, secrets,
		"UPDATE "+qualified+" SET v='bad' WHERE id=2", 5); err == nil || n != 1 {
		t.Fatalf("gate2 must fail with n=1, got n=%d err=%v", n, err)
	}
	if got := readV(2); got != "b" {
		t.Fatalf("gate2 must roll back, read=%q", got)
	}

	// ③ 行锁阻塞：另一连接持锁，更新必须在 ctx 超时内退出且不落库。
	url, urlErr := BuildURL(target, secrets)
	if urlErr != nil {
		t.Fatalf("BuildURL: %v", urlErr)
	}
	holder, err := sql.Open(driverName, url)
	if err != nil {
		t.Skipf("cannot open side connection: %v", err)
	}
	defer holder.Close()
	hctx, hcancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer hcancel()
	tx, err := holder.BeginTx(hctx, nil)
	if err != nil {
		t.Skipf("cannot begin side tx: %v", err)
	}
	if _, err := tx.ExecContext(hctx, "UPDATE "+qualified+" SET v='locked' WHERE id=2"); err != nil {
		_ = tx.Rollback()
		t.Skipf("cannot acquire row lock: %v", err)
	}
	lockCtx, lockCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer lockCancel()
	start := time.Now()
	_, lockErr := a.ExecSafeUpdateTx(lockCtx, target, secrets,
		"UPDATE "+qualified+" SET v='blocked' WHERE id=2", 1)
	elapsed := time.Since(start)
	_ = tx.Rollback()
	if lockErr == nil {
		t.Fatal("gate3 blocked update must fail")
	}
	if !core.IsKind(lockErr, core.ErrTimeout) && !core.IsKind(lockErr, core.ErrCanceled) {
		t.Fatalf("gate3 must map to timeout/canceled, got %v: %v", core.KindOf(lockErr), lockErr)
	}
	if elapsed > 25*time.Second {
		t.Fatalf("gate3 took %v, should exit near the 3s ctx deadline", elapsed)
	}
	if got := readV(2); got == "blocked" {
		t.Fatalf("gate3 must not persist blocked value, read=%q", got)
	}
	if inUse := db.Stats().InUse; inUse != 0 {
		t.Fatalf("pool still holds %d connections after gates", inUse)
	}
	t.Logf("safe-update gates ok: commit/rollback/lock-timeout(%v) verified", elapsed)
}
