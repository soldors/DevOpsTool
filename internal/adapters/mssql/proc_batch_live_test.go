package mssql

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestLiveLocalDBProcedureParamsBatch(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	target := fixture.target
	target.Database = "tempdb" // 私有 LocalDB 实例的临时库。
	target.ConnectUser = fixture.adminLogin
	secrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	a := New()
	t.Cleanup(a.Close)
	db := openIsolatedDB(t, ctx, target, secrets)
	defer db.Close()

	exec := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	for _, schema := range []string{"orders", "many_procs", "many_args"} {
		exec("CREATE SCHEMA " + quoteIdent(schema))
	}
	exec("CREATE PROCEDURE [orders].[Order ]] Stats] @city nvarchar(100), @top int OUTPUT AS SELECT @city")
	exec("CREATE PROCEDURE orders.NoArgs AS SELECT 1")

	req := browse.ProcRequest{Schema: "orders"}
	start := time.Now()
	list, params, err := a.ListProceduresWithParams(ctx, target, secrets, req)
	if err != nil || len(list) != 2 || len(params) != 2 {
		t.Fatalf("small catalog: list=%+v params=%+v err=%v", list, params, err)
	}
	t.Logf("small catalog with parameters: %v", time.Since(start))
	for _, proc := range list {
		req.Name = proc.Name
		direct, err := a.ProcedureParams(ctx, target, secrets, req)
		primed, ok := params[proc]
		if err != nil || !ok || !reflect.DeepEqual(primed, direct) {
			t.Fatalf("%+v: bundled=%+v direct=%+v err=%v", proc, primed, direct, err)
		}
		if proc.Name == "Order ] Stats" && (len(direct) != 2 || direct[0].DataType != "nvarchar(100)" || direct[1].Direction != browse.ProcParamOut) {
			t.Fatalf("wrong parameter metadata: %+v", direct)
		}
	}

	for i := 0; i < 13; i++ {
		exec(fmt.Sprintf("CREATE PROCEDURE many_procs.P%d AS SELECT 1", i))
	}
	fields := make([]string, 129)
	for i := range fields {
		fields[i] = fmt.Sprintf("@arg%d int", i)
	}
	exec("CREATE PROCEDURE many_args.Wide " + strings.Join(fields, ", ") + " AS SELECT 1")

	for schema, want := range map[string]int{"many_procs": 13, "many_args": 1} {
		list, params, err := a.ListProceduresWithParams(ctx, target, secrets, browse.ProcRequest{Schema: schema})
		if err != nil || len(list) != want || params != nil {
			t.Fatalf("%s should defer loading: procedures=%d params=%v err=%v", schema, len(list), params, err)
		}
	}
	full, err := a.ProcedureParams(ctx, target, secrets, browse.ProcRequest{Schema: "many_args", Name: "Wide"})
	if err != nil || len(full) != 129 {
		t.Fatalf("wide procedure on demand: parameters=%d err=%v", len(full), err)
	}
}
