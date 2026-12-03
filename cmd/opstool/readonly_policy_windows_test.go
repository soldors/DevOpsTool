package main

import (
	"strings"
	"testing"
)

func TestExplorerQueryCarriesOracleSchema(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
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
			t.Cleanup(d.painter.release)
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
	t.Cleanup(d.painter.release)
	s.assetID = "rw"
	d.app.assets = []asset{{id: "rw", name: "rw", driver: "PostgreSQL", readOnly: false}}
	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultWritable
	if d.batchStatementBlocked(s, 1, "DELETE FROM t", "postgres") {
		t.Fatal("writable policy should not block DELETE")
	}
}

func TestEffectiveReadOnlyPolicyMatrix(t *testing.T) {
	d, s := v4TestSession()
	s.assetID = "ro"
	s.explorer = explorerSession{}
	d.app.assets = []asset{{id: "ro", name: "ro", driver: "Oracle", readOnly: true}}
	t.Cleanup(d.painter.release)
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
