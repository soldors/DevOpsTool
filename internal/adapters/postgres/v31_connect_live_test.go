//go:build live && windows

package postgres

import (
	"context"
	"fmt"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Connect(t *testing.T) {
	f := newV31CatalogFixture(t)
	t.Run("C3121", func(t *testing.T) { testV31C3121(t, f) })
	t.Run("C3122", func(t *testing.T) { testV31C3122(t, f) })
	t.Run("C3123", func(t *testing.T) { testV31C3123(t, f) })
	t.Run("C3124", func(t *testing.T) { testV31C3124(t, f) })
	t.Run("C3125", func(t *testing.T) { testV31C3125(t, f) })
	t.Run("C3126", func(t *testing.T) { testV31C3126(t, f) })
	t.Run("C3127", func(t *testing.T) { testV31C3127(t, f) })
	t.Run("C3128", func(t *testing.T) { testV31C3128(t, f) })
	t.Run("C3129", func(t *testing.T) { testV31C3129(t, f) })
	t.Run("C3130", func(t *testing.T) { testV31C3130(t, f) })
}

func testV31C3121(t *testing.T, f *v31CatalogFixture) {
	port := v31FreePort(t)
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		target.Port = port
		_, err := New().Ping(context.Background(), target, secrets)
		if !core.IsKind(err, core.ErrAddress) {
			t.Fatalf("PG%d refused error = %v", major, err)
		}
		if strings.Contains(err.Error(), v31AdminPassword) {
			t.Fatalf("PG%d password leaked: %v", major, err)
		}
		t.Logf("PG%d refused_kind=address secret_scrubbed=true port=%d", major, port)
	}
}

func v31StallHandshake(t *testing.T) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	accepted := make(chan net.Conn, 1)
	var once sync.Once
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		accepted <- conn
		<-stop
		_ = conn.Close()
	}()
	cleanup := func() {
		once.Do(func() {
			close(stop)
			_ = ln.Close()
			select {
			case conn := <-accepted:
				_ = conn.Close()
			default:
			}
		})
	}
	t.Cleanup(cleanup)
	return ln.Addr().(*net.TCPAddr).Port, cleanup
}

func testV31C3122(t *testing.T, f *v31CatalogFixture) {
	port, cleanup := v31StallHandshake(t)
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		target.Port = port
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		started := time.Now()
		_, err := New().Ping(ctx, target, secrets)
		cancel()
		if !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("PG%d handshake timeout = %v", major, err)
		}
		if time.Since(started) > 2*time.Second {
			t.Fatalf("PG%d handshake cleanup too slow", major)
		}
		t.Logf("PG%d stalled_handshake_kind=timeout elapsed=%s", major, time.Since(started))
	}
	cleanup()
}

func testV31C3123(t *testing.T, f *v31CatalogFixture) {
	port, cleanup := v31StallHandshake(t)
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		stalled := target
		stalled.Port = port
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := New().Ping(ctx, stalled, secrets)
			done <- err
		}()
		time.Sleep(30 * time.Millisecond)
		cancel()
		if err := <-done; !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("PG%d canceled handshake = %v", major, err)
		}
		info, err := New().Ping(context.Background(), target, secrets)
		if err != nil || info.Database != v31Database {
			t.Fatalf("PG%d healthy retry info=%+v err=%v", major, info, err)
		}
		t.Logf("PG%d canceled_handshake_then_retry=ok", major)
	}
	cleanup()
}

func testV31C3124(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		if _, err := f.conn(t, major).Exec(context.Background(), `REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC`); err != nil {
			t.Fatal(err)
		}
		target, secrets := f.target(major, "v31_none", "v31-none-pw")
		a := New()
		dbs, _, err := a.Databases(context.Background(), target, secrets, core.Paging{Limit: 100})
		if err != nil {
			t.Fatalf("PG%d minimal Databases: %v", major, err)
		}
		if len(dbs) != 1 || dbs[0].Name != v31Database {
			t.Fatalf("PG%d minimal databases=%+v", major, dbs)
		}
		schemas, _, err := a.Schemas(context.Background(), target, secrets, v31Database, core.Paging{Limit: 100})
		if err != nil {
			t.Fatalf("PG%d minimal Schemas: %v", major, err)
		}
		for _, schema := range schemas {
			if strings.HasPrefix(schema.Name, "v31_") {
				t.Fatalf("PG%d inaccessible schema leaked: %+v", major, schemas)
			}
		}
		rows, page, err := a.Relations(context.Background(), target, secrets, v31Database, "v31_private", core.Paging{Limit: 100})
		if err != nil || len(rows) != 0 || page.Total != 0 {
			t.Fatalf("PG%d inaccessible relations rows=%+v page=%+v err=%v", major, rows, page, err)
		}
		columns, page, err := a.Columns(context.Background(), target, secrets, v31Database, "v31_private", "hidden", core.Paging{Limit: 100})
		if err != nil || len(columns) != 0 || page.Total != 0 {
			t.Fatalf("PG%d inaccessible columns rows=%+v page=%+v err=%v", major, columns, page, err)
		}
		t.Logf("PG%d minimal_role databases=1 inaccessible_schemas=0 inaccessible_relations=0 inaccessible_columns=0", major)
	}
}

func testV31C3125(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		schemas, _, err := a.Schemas(context.Background(), target, secrets, v31Database, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		visible := make(map[string]bool)
		for _, schema := range schemas {
			visible[schema.Name] = true
		}
		if !visible["v31_alpha"] || !visible["v31_beta"] || visible["v31_private"] {
			t.Fatalf("PG%d minimal schema visibility=%v", major, visible)
		}
		rows, _, err := a.Relations(context.Background(), target, secrets, v31Database, "v31_alpha", core.Paging{Limit: 100})
		if err != nil || !v31HasRelation(rows, "same_name") {
			t.Fatalf("PG%d granted relation missing: %+v %v", major, rows, err)
		}
		hidden, page, err := a.Relations(context.Background(), target, secrets, v31Database, "v31_private", core.Paging{Limit: 100})
		if err != nil || len(hidden) != 0 || page.Total != 0 {
			t.Fatalf("PG%d private relation leaked: %+v %+v %v", major, hidden, page, err)
		}
		hiddenColumns, page, err := a.Columns(context.Background(), target, secrets, v31Database, "v31_private", "hidden", core.Paging{Limit: 100})
		if err != nil || len(hiddenColumns) != 0 || page.Total != 0 {
			t.Fatalf("PG%d private columns leaked: %+v %+v %v", major, hiddenColumns, page, err)
		}
		t.Logf("PG%d minimal_role alpha_beta=visible private=hidden", major)
	}
}

func testV31C3126(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		target.TLSMode = core.TLSRequire
		_, err := New().Ping(context.Background(), target, secrets)
		if !core.IsKind(err, core.ErrTLS) {
			t.Fatalf("PG%d TLS negative = %v", major, err)
		}
		if strings.Contains(err.Error(), v31AdminPassword) {
			t.Fatalf("PG%d TLS error leaked password: %v", major, err)
		}
		t.Logf("PG%d tls_require_without_server_ssl=ErrTLS secret_scrubbed=true", major)
	}
}

func testV31C3127(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		target.AssetName = fmt.Sprintf("PG%d 回环标签", major)
		before := target
		info, err := New().Ping(context.Background(), target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(target, before) || target.Host != "127.0.0.1" || target.AssetName != before.AssetName || info.Database != v31Database {
			t.Fatalf("PG%d target changed before=%+v after=%+v info=%+v", major, before, target, info)
		}
		t.Logf("PG%d host=%q asset_label=%q database=%q target_frozen=true", major, target.Host, target.AssetName, info.Database)
	}
}

func testV31C3128(t *testing.T, f *v31CatalogFixture) {
	const name = "v31 db;中文"
	for _, major := range []int{15, 16} {
		if _, err := f.conn(t, major).Exec(context.Background(), `CREATE DATABASE `+QuoteIdentifier(name)); err != nil {
			t.Fatal(err)
		}
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		target.Database = name
		info, err := New().Ping(context.Background(), target, secrets)
		if err != nil || info.Database != name {
			t.Fatalf("PG%d special database info=%+v err=%v", major, info, err)
		}
		t.Logf("PG%d special_database=%q roundtrip=true", major, name)
	}
}

func v31ActivityCount(t *testing.T, f *v31CatalogFixture, major int, where string, args ...any) int {
	t.Helper()
	var count int
	if err := f.conn(t, major).QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=$1 `+where, append([]any{v31Database}, args...)...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func v31WaitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func testV31C3129(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		a := New()
		pool, err := a.OpenPool(context.Background(), target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := pool.Conn(context.Background())
		if err != nil {
			pool.Close()
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := conn.Exec(ctx, `SELECT pg_sleep(10)`)
			done <- err
		}()
		v31WaitFor(t, "active pg_sleep", func() bool {
			return v31ActivityCount(t, f, major, `AND state='active' AND query LIKE 'SELECT pg_sleep%'`) == 1
		})
		cancel()
		if err := <-done; err == nil {
			t.Fatalf("PG%d canceled pool query unexpectedly succeeded", major)
		}
		conn.Release()
		pool.Close()
		v31WaitFor(t, "pool sessions to close", func() bool {
			return v31ActivityCount(t, f, major, `AND pid<>pg_backend_pid()`) == 0
		})
		t.Logf("PG%d pool_close active_sessions=0", major)
	}
}

type v31ErrorPair struct {
	kind    core.ErrorKind
	message string
}

func testV31C3130(t *testing.T, f *v31CatalogFixture) {
	collect := func(major int) map[string]v31ErrorPair {
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		out := make(map[string]v31ErrorPair)
		auth := core.Secrets{"username": "postgres", "password": "wrong-secret"}
		_, err := New().Ping(context.Background(), target, auth)
		out["auth"] = v31ErrorPair{errKind(err), err.Error()}
		missing := target
		missing.Database = "v31_missing"
		_, err = New().Ping(context.Background(), missing, secrets)
		out["missing"] = v31ErrorPair{errKind(err), err.Error()}
		tlsTarget := target
		tlsTarget.TLSMode = core.TLSRequire
		_, err = New().Ping(context.Background(), tlsTarget, secrets)
		out["tls"] = v31ErrorPair{errKind(err), err.Error()}
		return out
	}
	pg15, pg16 := collect(15), collect(16)
	for _, name := range []string{"auth", "missing", "tls"} {
		if pg15[name].kind != pg16[name].kind {
			t.Fatalf("%s kind differs PG15=%v PG16=%v", name, pg15[name], pg16[name])
		}
		if strings.Contains(pg15[name].message, v31AdminPassword) || strings.Contains(pg16[name].message, v31AdminPassword) {
			t.Fatalf("%s password leaked", name)
		}
		t.Logf("%s PG15_kind=%s PG16_kind=%s messages_equal=%v", name, pg15[name].kind, pg16[name].kind, pg15[name].message == pg16[name].message)
	}
}

func errKind(err error) core.ErrorKind {
	if ce, ok := err.(*core.Error); ok {
		return ce.Kind
	}
	return core.ErrInternal
}
