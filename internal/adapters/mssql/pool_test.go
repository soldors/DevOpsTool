package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
)

type poolConnector struct {
	opens    atomic.Int64
	pingHook func(context.Context) error
}

type poolDriver struct{}

type poolConn struct{ owner *poolConnector }

func (c *poolConnector) Connect(context.Context) (driver.Conn, error) {
	c.opens.Add(1)
	return &poolConn{owner: c}, nil
}
func (c *poolConnector) Driver() driver.Driver          { return poolDriver{} }
func (poolDriver) Open(string) (driver.Conn, error)     { return nil, errors.New("use connector") }
func (c *poolConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (c *poolConn) Close() error                        { return nil }
func (c *poolConn) Begin() (driver.Tx, error)           { return nil, errors.New("not supported") }
func (c *poolConn) Ping(ctx context.Context) error {
	if c.owner.pingHook != nil {
		return c.owner.pingHook(ctx)
	}
	return nil
}
func (c *poolConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return nil, errors.New("not implemented")
}

func installPoolOpener(t *testing.T, opener func(string) (*sql.DB, error)) {
	t.Helper()
	previous := openPoolDB
	openPoolDB = opener
	t.Cleanup(func() {
		closePools()
		openPoolDB = previous
	})
}

func poolTarget(database string) core.Target {
	return core.Target{Driver: core.DriverMSSQL, Host: "POOL-FIXTURE.invalid", Port: 1433,
		Database: database, ConnectUser: "reader"}
}

func TestPoolKeyTracksEffectiveCredentialIdentity(t *testing.T) {
	base := poolTarget("")
	base.ConnectUser = ""
	secrets := core.Secrets{"username": "reader", "password": "old-secret"}
	first, err := poolKey(base, secrets)
	if err != nil {
		t.Fatal(err)
	}
	explicit := base
	explicit.ConnectUser = "reader"
	same, err := poolKey(explicit, core.Secrets{"password": "old-secret"})
	if err != nil || first != same {
		t.Fatalf("effective SQL identity was not normalized: %v", err)
	}
	defaultDB := base
	defaultDB.Database = "master"
	master, err := poolKey(defaultDB, secrets)
	if err != nil || first != master {
		t.Fatalf("default database identity changed: %v", err)
	}
	for name, mutate := range map[string]func(*core.Target, *core.Secrets){
		"password": func(_ *core.Target, s *core.Secrets) { (*s)["password"] = "rotated-secret" },
		"user":     func(target *core.Target, s *core.Secrets) { (*s)["username"] = "other" },
		"database": func(target *core.Target, _ *core.Secrets) { target.Database = "other" },
		"tls":      func(target *core.Target, _ *core.Secrets) { target.TLSMode = core.TLSDisable },
		"intent":   func(target *core.Target, _ *core.Secrets) { target.ReadOnly = true },
	} {
		target, rotated := base, core.Secrets{"username": "reader", "password": "old-secret"}
		mutate(&target, &rotated)
		key, err := poolKey(target, rotated)
		if err != nil || key == first {
			t.Fatalf("%s did not change pool identity: %v", name, err)
		}
	}
	if len(first) != 64 || strings.Contains(first, "old-secret") || strings.Contains(first, "reader") || strings.Contains(first, "server=") {
		t.Fatalf("pool key exposed connection material: %q", first)
	}
	if runtime.GOOS == "windows" {
		integrated := base
		integrated.ConnectUser = ""
		key, err := poolKey(integrated, nil)
		if err != nil || key == first {
			t.Fatalf("integrated and SQL authentication shared a pool: %v", err)
		}
	}
}

func TestPoolReuseRotationAndInFlightProtection(t *testing.T) {
	oldConnector := &previewConnector{columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(7)}}}
	newConnector := &poolConnector{}
	var calls atomic.Int64
	installPoolOpener(t, func(string) (*sql.DB, error) {
		if calls.Add(1) == 1 {
			return sql.OpenDB(oldConnector), nil
		}
		return sql.OpenDB(newConnector), nil
	})
	target := poolTarget("demo")
	secrets := core.Secrets{"password": "old"}
	oldDB, err := pooledDB(context.Background(), target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := oldDB.QueryContext(context.Background(), "SELECT [id]")
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := pooledDB(context.Background(), target, core.Secrets{"password": "new"})
	if err != nil {
		t.Fatal(err)
	}
	if rotated == oldDB {
		t.Fatal("credential rotation reused the old pool")
	}
	if err := oldDB.PingContext(context.Background()); err == nil {
		t.Fatal("rotated pool remained open for new queries")
	}
	if !rows.Next() {
		t.Fatalf("in-flight row was interrupted: %v", rows.Err())
	}
	var id int64
	if err := rows.Scan(&id); err != nil || id != 7 {
		t.Fatalf("in-flight result changed: id=%d err=%v", id, err)
	}
	_ = rows.Close()
	stats := poolSnapshot()
	if stats.Count != 1 || stats.Open != 1 || stats.InUse != 0 {
		t.Fatalf("pool resources after rotation: %+v", stats)
	}
}

func TestPoolCapacityAndConcurrentCreation(t *testing.T) {
	var calls atomic.Int64
	installPoolOpener(t, func(string) (*sql.DB, error) {
		calls.Add(1)
		return sql.OpenDB(&poolConnector{}), nil
	})
	var first *sql.DB
	for i := 0; i <= maxPoolCount; i++ {
		db, err := pooledDB(context.Background(), poolTarget(fmt.Sprintf("db%d", i)), core.Secrets{"password": "p"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = db
		}
	}
	if stats := poolSnapshot(); stats.Count != maxPoolCount || stats.Open != maxPoolCount {
		t.Fatalf("pool capacity was not enforced: %+v", stats)
	}
	if err := first.PingContext(context.Background()); err == nil {
		t.Fatal("least recently used pool was not retired")
	}

	closePools()
	const workers = 24
	start := make(chan struct{})
	results := make(chan *sql.DB, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			db, err := pooledDB(context.Background(), poolTarget("shared"), core.Secrets{"password": "p"})
			if err != nil {
				errs <- err
				return
			}
			results <- db
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var shared *sql.DB
	for db := range results {
		if shared == nil {
			shared = db
		} else if db != shared {
			t.Fatal("concurrent creation returned different pools for one identity")
		}
	}
	if stats := poolSnapshot(); stats.Count != 1 || stats.Open != 1 || stats.Idle != 1 {
		t.Fatalf("concurrent pool cleanup: %+v", stats)
	}
	New().Close()
	if stats := poolSnapshot(); stats.Count != 0 || stats.Open != 0 {
		t.Fatalf("close did not return resources to baseline: %+v", stats)
	}
}

func TestPoolSlowCreationCannotReverseCredentialRotation(t *testing.T) {
	closePools()
	oldDB := sql.OpenDB(&poolConnector{})
	newDB := sql.OpenDB(&poolConnector{})
	t.Cleanup(func() { _ = oldDB.Close(); _ = newDB.Close() })
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseOld := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseOld)
	var calls atomic.Int64
	installPoolOpener(t, func(string) (*sql.DB, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			return oldDB, nil
		}
		return newDB, nil
	})
	target := poolTarget("demo")
	type outcome struct {
		db  *sql.DB
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		db, err := pooledDB(context.Background(), target, core.Secrets{"password": "old"})
		done <- outcome{db: db, err: err}
	}()
	<-entered
	rotated, err := pooledDB(context.Background(), target, core.Secrets{"password": "new"})
	if err != nil {
		t.Fatal(err)
	}
	releaseOld()
	stale := <-done
	if !core.IsKind(stale.err, core.ErrAuth) || stale.db != nil {
		t.Fatalf("slow old credential was not rejected: db=%v err=%v", stale.db, stale.err)
	}
	if err := oldDB.PingContext(context.Background()); err == nil {
		t.Fatal("rejected slow pool remained open")
	}
	if err := rotated.PingContext(context.Background()); err != nil {
		t.Fatalf("new credential pool was retired by stale creation: %v", err)
	}
	if stats := poolSnapshot(); stats.Count != 1 || stats.Open != 1 || stats.Idle != 1 || stats.InUse != 0 {
		t.Fatalf("pool state after stale creation: %+v", stats)
	}
}

func TestPoolCloseDuringCreationDoesNotReopen(t *testing.T) {
	closePools()
	pendingDB := sql.OpenDB(&poolConnector{})
	t.Cleanup(func() { _ = pendingDB.Close() })
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releasePending := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releasePending)
	installPoolOpener(t, func(string) (*sql.DB, error) {
		close(entered)
		<-release
		return pendingDB, nil
	})
	done := make(chan error, 1)
	go func() {
		_, err := pooledDB(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"})
		done <- err
	}()
	<-entered
	closePools()
	releasePending()
	if err := <-done; !core.IsKind(err, core.ErrState) {
		t.Fatalf("creation after close was not rejected: %v", err)
	}
	if err := pendingDB.PingContext(context.Background()); err == nil {
		t.Fatal("pending database remained open after close")
	}
	if stats := poolSnapshot(); stats.Count != 0 || stats.Open != 0 || stats.Idle != 0 || stats.InUse != 0 {
		t.Fatalf("close during creation reopened resources: %+v", stats)
	}
}

func TestPoolClosedGenerationCannotReuseNewPool(t *testing.T) {
	closePools()
	oldDB := sql.OpenDB(&poolConnector{})
	freshDB := sql.OpenDB(&poolConnector{})
	t.Cleanup(func() { _ = oldDB.Close(); _ = freshDB.Close() })
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseOld := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseOld)
	var calls atomic.Int64
	installPoolOpener(t, func(string) (*sql.DB, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			return oldDB, nil
		}
		return freshDB, nil
	})
	target := poolTarget("demo")
	secrets := core.Secrets{"password": "p"}
	type outcome struct {
		db  *sql.DB
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		db, err := pooledDB(context.Background(), target, secrets)
		done <- outcome{db: db, err: err}
	}()
	<-entered
	closePools()
	fresh, err := pooledDB(context.Background(), target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	releaseOld()
	stale := <-done
	if stale.db != nil || !core.IsKind(stale.err, core.ErrState) {
		t.Fatalf("pre-close acquisition was not rejected: db=%v err=%v", stale.db, stale.err)
	}
	if err := oldDB.PingContext(context.Background()); err == nil {
		t.Fatal("stale candidate remained open")
	}
	if fresh != freshDB {
		t.Fatal("new generation did not retain its own pool")
	}
	if err := fresh.PingContext(context.Background()); err != nil {
		t.Fatalf("new generation pool was retired by stale creation: %v", err)
	}
	if stats := poolSnapshot(); stats.Count != 1 || stats.Open != 1 || stats.Idle != 1 || stats.InUse != 0 {
		t.Fatalf("pool state after stale generation completion: %+v", stats)
	}
}

func TestPoolCanceledCreationDoesNotRegisterCandidate(t *testing.T) {
	closePools()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	candidate := sql.OpenDB(&poolConnector{pingHook: func(context.Context) error {
		cancel()
		return nil
	}})
	t.Cleanup(func() { _ = candidate.Close() })
	installPoolOpener(t, func(string) (*sql.DB, error) { return candidate, nil })
	db, err := pooledDB(ctx, poolTarget("demo"), core.Secrets{"password": "p"})
	if db != nil || !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("canceled creation was accepted: db=%v err=%v", db, err)
	}
	if err := candidate.PingContext(context.Background()); err == nil {
		t.Fatal("canceled candidate remained open")
	}
	if stats := poolSnapshot(); stats.Count != 0 || stats.Open != 0 || stats.Idle != 0 || stats.InUse != 0 {
		t.Fatalf("canceled creation registered resources: %+v", stats)
	}
}

func TestRunQueryRetriesStaleConnectionOnlyBeforeFirstRow(t *testing.T) {
	connector := &previewConnector{columns: []string{"id"}, types: []string{"bigint"},
		values: [][]driver.Value{{int64(1)}}, queryErrors: []error{errors.New("tcp connection reset")}}
	installPoolOpener(t, func(string) (*sql.DB, error) { return sql.OpenDB(connector), nil })
	target := poolTarget("demo")
	target.ReadOnly = true
	reports := 0
	snapshot, err := New().RunQueryWithProgress(context.Background(), target, core.Secrets{"password": "p"},
		"SELECT [id]", 10, func(int, bool) { reports++ })
	if err != nil || snapshot.ReadRows != 1 || reports != 1 || len(connector.queries) != 2 {
		t.Fatalf("stale retry: snapshot=%+v reports=%d queries=%q err=%v", snapshot, reports, connector.queries, err)
	}

	closePools()
	connector = &previewConnector{columns: []string{"id"}, types: []string{"bigint"},
		values: [][]driver.Value{{int64(1)}}, rowsErr: errors.New("tcp connection reset")}
	installPoolOpener(t, func(string) (*sql.DB, error) { return sql.OpenDB(connector), nil })
	if _, err := New().RunQuery(context.Background(), target, core.Secrets{"password": "p"}, "SELECT [id]", 10); !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("post-row stream error changed: %v", err)
	}
	if len(connector.queries) != 1 {
		t.Fatalf("partial result was retried: %q", connector.queries)
	}
}
