package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/credentials"
	coreexec "opstool/internal/core/exec"
)

func TestExplorerQueryCarriesOracleSchema(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s := d.newExplorerQuerySchema("ora", "ORCL", "SCOTT", "emp", "SELECT 1 FROM DUAL")
	if s == nil || s.ctxSchema != "SCOTT" || s.Context().Schema != "SCOTT" {
		t.Fatalf("schema context=%+v", s)
	}
}

func TestMultiStatementBatchBlocksSecondWrite(t *testing.T) {
	for _, policy := range []struct {
		name    string
		setting ReadOnlyPolicy
		unlock  bool
	}{
		{"default-readonly-locked", ReadOnlyDefaultReadOnly, false},
		{"force-locked", ReadOnlyForceLocked, true},
	} {
		t.Run(policy.name, func(t *testing.T) {
			d, s := v4TestSession()
			t.Cleanup(func() { p17ReleaseWindowGDI(d) })
			s.assetID = "ro"
			d.app.assets = []asset{{id: "ro", name: "ro", driver: "PostgreSQL", readOnly: true}}
			d.app.settings.ReadOnlyPolicy = policy.setting
			s.readOnlyOverride = policy.unlock
			statements := []string{"SELECT 1", "DELETE FROM t"}
			if d.beginScriptBatchStrict(s, statements, "SELECT 1;\nDELETE FROM t;", true, "多语句") {
				t.Fatal("batch should be blocked before starting")
			}
			if s.batchRun != nil {
				t.Fatal("blocked batch must not start")
			}
			joined := strings.Join(s.batchLog, "\n")
			if !strings.Contains(joined, "第 2 条") && !strings.Contains(joined, "批次 2") {
				t.Fatalf("batch log should report the blocked statement: %q", joined)
			}
		})
	}
}

func TestMultiStatementBatchAllowsSelectUnderWritable(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s.assetID = "rw"
	d.app.assets = []asset{{id: "rw", name: "rw", driver: "PostgreSQL", readOnly: false}}
	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultWritable
	if d.batchStatementBlocked(s, 1, "DELETE FROM t", "postgres") {
		t.Fatal("writable policy should not block DELETE")
	}
}

func TestSettingsReadOnlyProtectionLivePostgres(t *testing.T) {
	if os.Getenv("OPSTOOL_SETTINGS_SQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_SETTINGS_SQL_LIVE=1 for the isolated PostgreSQL settings test")
	}
	port, stop := startUIPostgres(t)
	defer stop()
	if err := uiPostgresExec(t, port, "CREATE TABLE policy_probe (id integer PRIMARY KEY); CREATE ROLE policy_reader LOGIN"); err != nil {
		t.Fatal(err)
	}
	workbench, err := openLiveWorkbench(t.TempDir(), func(core.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer workbench.close()

	rec := assets.Record{
		ID: "policy-probe", Name: "Policy probe", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: port, Database: "postgres",
		ReadOnly: true, TLSMode: core.TLSDisable, CredentialRef: "policy-probe",
	}
	if err := workbench.assets.Save(rec); err != nil {
		t.Fatal(err)
	}
	setUser := func(name string) {
		t.Helper()
		if err := workbench.creds.Put(rec.CredentialRef, credentials.KindUserPass, map[string]string{"username": name, "password": "unused"}); err != nil {
			t.Fatal(err)
		}
	}
	setUser("postgres")
	d := &nativeWindow{app: newAppState(), live: workbench}
	tab := d.app.currentSession()
	tab.assetID = string(rec.ID)

	run := func(policy ReadOnlyPolicy, sql string) error {
		t.Helper()
		d.app.settings.ReadOnlyPolicy = policy
		target, ok := d.liveSQLTarget(tab)
		if !ok {
			t.Fatal("saved PostgreSQL target did not resolve")
		}
		_, err := workbench.queries.Run(context.Background(), coreexec.Request{
			SessionID: "policy-probe", Target: target, SQL: sql, Timeout: 5 * time.Second,
		})
		return err
	}
	if err := run(ReadOnlyDefaultReadOnly, "INSERT INTO policy_probe VALUES (1)"); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("default setting should enforce a read-only database session, got %v", err)
	}
	if err := run(ReadOnlyProtectionOff, "INSERT INTO policy_probe VALUES (2) RETURNING id"); err != nil {
		t.Fatalf("with application protection disabled, a writable PostgreSQL account should be able to insert: %v", err)
	}
	if err := run(ReadOnlyForceLocked, "INSERT INTO policy_probe VALUES (3)"); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("force-locked setting should restore database read-only enforcement, got %v", err)
	}
	setUser("policy_reader")
	if err := run(ReadOnlyProtectionOff, "INSERT INTO policy_probe VALUES (4)"); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("application setting should respect the database role, got %v", err)
	}
	got, err := uiPostgresQuery(t, port, "SELECT id FROM policy_probe")
	if err != nil || got != "2" {
		t.Fatalf("expected exactly the authorized write, got %q (%v)", got, err)
	}
}

func TestEffectiveReadOnlyPolicyMatrix(t *testing.T) {
	d, s := v4TestSession()
	s.assetID = "ro"
	s.explorer = explorerSession{}
	d.app.assets = []asset{{id: "ro", name: "ro", driver: "Oracle", readOnly: true}}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	rec := connRecord{ReadOnly: true}

	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultReadOnly
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyDefaultReadOnly {
		t.Fatalf("default=%v", got)
	}
	if d.allowWriteSQL(s, "BEGIN NULL; END;", "oracle") {
		t.Fatal("default read-only allowed PL/SQL")
	}
	s.readOnlyOverride = true
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyWritable {
		t.Fatalf("unlocked=%v", got)
	}
	if !d.allowWriteSQL(s, "BEGIN NULL; END;", "oracle") {
		t.Fatal("unlocked tab blocked PL/SQL")
	}
	s.readOnlyOverride = false
	d.app.settings.ReadOnlyPolicy = ReadOnlyForceLocked
	s.readOnlyOverride = true
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyLockedReadOnly {
		t.Fatalf("locked=%v", got)
	}
	if d.allowWriteSQL(s, "BEGIN NULL; END;", "oracle") {
		t.Fatal("locked tab allowed PL/SQL")
	}
}
