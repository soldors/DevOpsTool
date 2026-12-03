package main

import "testing"

func TestExplorerQueryCarriesOracleSchema(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	s := d.newExplorerQuerySchema("ora", "ORCL", "SCOTT", "emp", "SELECT 1 FROM DUAL")
	if s == nil || s.ctxSchema != "SCOTT" || s.Context().Schema != "SCOTT" {
		t.Fatalf("schema context=%+v", s)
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
