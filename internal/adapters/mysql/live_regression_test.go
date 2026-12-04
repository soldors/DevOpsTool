package mysql

// live_regression_test.go · MySQL 第一批真库回归（默认 Skip）。
//
// 启用方式：
//
//	OPSTOOL_MYSQL_LIVE=1
//	OPSTOOL_MYSQL_HOST=127.0.0.1  OPSTOOL_MYSQL_PORT=3306
//	OPSTOOL_MYSQL_USER=ro         OPSTOOL_MYSQL_PASSWORD=***
//	OPSTOOL_MYSQL_DB=opstool_test
//	可选：OPSTOOL_MYSQL_WRITE_USER / OPSTOOL_MYSQL_WRITE_PASSWORD（安全更新门禁用）
//
// 未设置 OPSTOOL_MYSQL_LIVE=1 时全部 Skip，不影响常规 go test。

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

func envOrMySQL(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// liveMySQLIdentity 组装只读目标；缺关键变量时 Skip。
func liveMySQLIdentity(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	if os.Getenv("OPSTOOL_MYSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MYSQL_LIVE=1 and OPSTOOL_MYSQL_HOST/USER/PASSWORD/DB to run MySQL live regression")
	}
	host := strings.TrimSpace(os.Getenv("OPSTOOL_MYSQL_HOST"))
	user := strings.TrimSpace(os.Getenv("OPSTOOL_MYSQL_USER"))
	database := strings.TrimSpace(os.Getenv("OPSTOOL_MYSQL_DB"))
	if host == "" || user == "" || database == "" {
		t.Skip("OPSTOOL_MYSQL_HOST/USER/DB are required")
	}
	port, _ := strconv.Atoi(envOrMySQL("OPSTOOL_MYSQL_PORT", "3306"))
	target := core.Target{
		AssetID: "live-mysql", Driver: core.DriverMySQL, Host: host, Port: port,
		Database: database, ConnectUser: user, ReadOnly: true,
	}
	secrets := core.Secrets{
		"username": user,
		"password": os.Getenv("OPSTOOL_MYSQL_PASSWORD"),
	}
	return target, secrets
}

// liveMySQLWriter 返回可写目标（安全更新门禁用）；未配置时 Skip。
func liveMySQLWriter(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	target, secrets := liveMySQLIdentity(t)
	user := strings.TrimSpace(os.Getenv("OPSTOOL_MYSQL_WRITE_USER"))
	if user == "" {
		t.Skip("set OPSTOOL_MYSQL_WRITE_USER/PASSWORD (a writable identity) to run safe-update gating")
	}
	target.ReadOnly = false
	target.ConnectUser = user
	secrets["username"] = user
	secrets["password"] = os.Getenv("OPSTOOL_MYSQL_WRITE_PASSWORD")
	return target, secrets
}

// liveMySQLAdapter 用显式 *sql.DB 驱动适配器，便于断言 db.Stats().InUse 归零。
func liveMySQLAdapter(t *testing.T, target core.Target, secrets core.Secrets) (*Adapter, *sql.DB) {
	t.Helper()
	dsn, err := BuildDSN(target, secrets)
	if err != nil {
		t.Fatalf("BuildDSN: %v", err)
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	db.SetMaxOpenConns(8)
	a := New()
	a.openDB = func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }
	t.Cleanup(func() { _ = db.Close() })
	return a, db
}

// TestLiveMySQLReadOnlyAndCatalog 覆盖只读拦截与目录分页。'
func TestLiveMySQLReadOnlyAndCatalog(t *testing.T) {
	target, secrets := liveMySQLIdentity(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := New()
	defer a.CloseAll()

	// 只读会话必须拦截写语句。
	if _, err := a.RunQuery(ctx, target, secrets, "UPDATE mysql.user SET host=host", 10); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("write must be rejected as ErrPermission, got %v", err)
	}
	// 只读查询可用，并带上服务端版本便于记录。
	version, err := a.RunQuery(ctx, target, secrets, "SELECT VERSION()", 10)
	if err != nil {
		t.Fatalf("version query: %v", err)
	}
	if len(version.Rows) == 0 {
		t.Fatal("version query returned no rows")
	}
	t.Logf("MySQL version=%s", version.Rows[0][0].Text)

	// 目录分页：Databases / Schemas / Relations / Columns。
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
	schema := target.Database
	if len(schemas) > 0 && schemas[0].Name != "" {
		schema = schemas[0].Name
	}
	relations, _, err := a.Relations(ctx, target, secrets, target.Database, schema, core.Paging{Limit: 50})
	if err != nil {
		t.Fatalf("Relations: %v", err)
	}
	if len(relations) == 0 {
		t.Skip("no visible relation in the target database; catalog paging partial check only")
	}
	table := relations[0].Name
	columns, _, err := a.Columns(ctx, target, secrets, target.Database, schema, table, core.Paging{Limit: 2})
	if err != nil {
		t.Fatalf("Columns(%s): %v", table, err)
	}
	if len(columns) > 2 {
		t.Fatalf("Columns ignored page limit: %d", len(columns))
	}
	t.Logf("catalog paging ok: dbs=%d schemas=%d relations=%d columns(%s)=%d",
		len(dbs), len(schemas), len(relations), table, len(columns))
}

// TestLiveMySQLCancelAndTimeout 覆盖查询取消与超时分类。
func TestLiveMySQLCancelAndTimeout(t *testing.T) {
	target, secrets := liveMySQLIdentity(t)
	a, db := liveMySQLAdapter(t, target, secrets)
	defer a.CloseAll()

	cancelCtx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	if _, err := a.RunQuery(cancelCtx, target, secrets, "SELECT SLEEP(10)", 10); err == nil {
		t.Fatal("expected cancellation error")
	} else if !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("cancel must map to ErrCanceled/ErrTimeout, got %v: %v", core.KindOf(err), err)
	}

	timeoutCtx, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	if _, err := a.RunQuery(timeoutCtx, target, secrets, "SELECT SLEEP(10)", 10); !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("deadline must map to ErrTimeout, got %v: %v", core.KindOf(err), err)
	}
	// 取消/超时后连接必须归还池。
	if inUse := db.Stats().InUse; inUse != 0 {
		t.Fatalf("pool still holds %d connections after cancel/timeout", inUse)
	}
}

// TestLiveMySQLSafeUpdateGates 覆盖三条安全更新门禁：
// 行数一致提交、行数不一致回滚、行锁阻塞在 ctx 超时内退出。
func TestLiveMySQLSafeUpdateGates(t *testing.T) {
	target, secrets := liveMySQLWriter(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a, db := liveMySQLAdapter(t, target, secrets)
	defer a.CloseAll()

	table := envOrMySQL("OPSTOOL_MYSQL_SAFE_TABLE", "opstool_safe_update")
	setup := []string{
		"DROP TABLE IF EXISTS " + table,
		"CREATE TABLE " + table + " (id INT PRIMARY KEY, v VARCHAR(32)) ENGINE=InnoDB",
		"INSERT INTO " + table + " VALUES (1,'a'),(2,'b')",
	}
	for _, s := range setup {
		if _, err := a.RunQuery(ctx, target, secrets, s, 10); err != nil {
			t.Fatalf("fixture %q: %v", s, err)
		}
	}
	t.Cleanup(func() {
		cleanCtx, cc := context.WithTimeout(context.Background(), 20*time.Second)
		defer cc()
		_, _ = a.RunQuery(cleanCtx, target, secrets, "DROP TABLE IF EXISTS "+table, 10)
	})

	readV := func(id int) string {
		t.Helper()
		snap, err := a.RunQuery(ctx, target, secrets,
			"SELECT v FROM "+table+" WHERE id="+strconv.Itoa(id), 10)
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
		"UPDATE "+table+" SET v='ok1' WHERE id=1", 1); err != nil || n != 1 {
		t.Fatalf("gate1 commit: n=%d err=%v", n, err)
	}
	if got := readV(1); got != "ok1" {
		t.Fatalf("gate1 not persisted, read=%q", got)
	}

	// ② 行数不一致 → 回滚（v=2 保持不变）。
	if n, err := a.ExecSafeUpdateTx(ctx, target, secrets,
		"UPDATE "+table+" SET v='bad' WHERE id=2", 5); err == nil || n != 1 {
		t.Fatalf("gate2 must fail with n=1, got n=%d err=%v", n, err)
	}
	if got := readV(2); got != "b" {
		t.Fatalf("gate2 must roll back, read=%q", got)
	}

	// ③ 行锁阻塞：独占连接持锁，另起事务在 ctx 超时内退出且不留半提交。
	sideDSN, sideErr := BuildDSN(target, secrets)
	if sideErr != nil {
		t.Fatalf("BuildDSN: %v", sideErr)
	}
	holder, err := sql.Open(driverName, sideDSN)
	if err != nil {
		t.Skipf("cannot open side connection: %v", err)
	}
	defer holder.Close()
	tx, err := holder.BeginTx(ctx, nil)
	if err != nil {
		t.Skipf("cannot begin side tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET v='locked' WHERE id=2"); err != nil {
		_ = tx.Rollback()
		t.Skipf("cannot acquire row lock: %v", err)
	}
	lockCtx, lockCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer lockCancel()
	start := time.Now()
	_, lockErr := a.ExecSafeUpdateTx(lockCtx, target, secrets,
		"UPDATE "+table+" SET v='blocked' WHERE id=2", 1)
	elapsed := time.Since(start)
	_ = tx.Rollback()
	if lockErr == nil {
		t.Fatal("gate3 blocked update must fail")
	}
	if !core.IsKind(lockErr, core.ErrTimeout) && !core.IsKind(lockErr, core.ErrCanceled) {
		t.Fatalf("gate3 must map to timeout/canceled, got %v: %v", core.KindOf(lockErr), lockErr)
	}
	if elapsed > 15*time.Second {
		t.Fatalf("gate3 took %v, should exit near the 2s ctx deadline", elapsed)
	}
	if got := readV(2); got == "blocked" {
		t.Fatalf("gate3 must not persist blocked value, read=%q", got)
	}
	if inUse := db.Stats().InUse; inUse != 0 {
		t.Fatalf("pool still holds %d connections after gates", inUse)
	}
	t.Logf("safe-update gates ok: commit/rollback/lock-timeout(%v) all verified", elapsed)
}
