package tracer

import "testing"

func TestFilterSpecHideNoise(t *testing.T) {
	noise := []string{
		"COMMIT", "COMMIT;", "rollback", "ROLLBACK WORK",
		"SELECT SYSDATE FROM DUAL", "select  sysdate\n from  dual",
		"SELECT 1 FROM DUAL", "begin DBMS_TRANSACTION.local... end;",
	}
	for _, sql := range noise {
		ev := TraceEvent{Engine: EngineOracle, Kind: KindSQL, SQL: sql}
		if (FilterSpec{HideNoise: true}).Match(ev) {
			t.Fatalf("HideNoise did not filter %q", sql)
		}
		if !(FilterSpec{}).Match(ev) {
			t.Fatalf("default filter filtered %q", sql)
		}
	}
	normal := TraceEvent{Engine: EngineOracle, Kind: KindSQL, SQL: "SELECT empno FROM emp WHERE empno = :p"}
	if !(FilterSpec{HideNoise: true}).Match(normal) {
		t.Fatal("HideNoise filtered a normal query")
	}
	if (FilterSpec{HideNoise: true}).Match(TraceEvent{Kind: "COMMIT", SQL: "COMMIT"}) != false {
		t.Fatal("HideNoise did not filter COMMIT kind")
	}
}
