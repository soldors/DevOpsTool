package mssql

import (
	"context"
	"database/sql/driver"
	"testing"

	"opstool/internal/core"
)

func TestExplainStructuredUsesShowplanAllAndRestoresSession(t *testing.T) {
	connector := &previewConnector{
		planColumns: []string{"StmtText", "PhysicalOp", "EstimateRows", "TotalSubtreeCost"},
		planTypes:   []string{"nvarchar", "nvarchar", "float", "float"},
		planValues: [][]driver.Value{{
			"SELECT * FROM [dbo].[biz_visit_info]", "Clustered Index Scan", float64(3600), 0.42,
		}},
	}
	installExplainConnector(t, connector)
	adapter := New()
	snapshot, err := adapter.ExplainStructured(context.Background(), poolTarget("demo"),
		core.Secrets{"password": "p"}, "SELECT * FROM [dbo].[biz_visit_info]")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Columns) != 4 || snapshot.Columns[1].Name != "PhysicalOp" {
		t.Fatalf("structured columns: %+v", snapshot.Columns)
	}
	if len(snapshot.Rows) != 1 || snapshot.Rows[0][1].Text != "Clustered Index Scan" {
		t.Fatalf("structured rows: %+v", snapshot.Rows)
	}
	if len(connector.execs) != 2 || connector.execs[0] != "SET SHOWPLAN_ALL ON" ||
		connector.execs[1] != "SET SHOWPLAN_ALL OFF" {
		t.Fatalf("showplan lifecycle: %q", connector.execs)
	}
	if connector.closed != 0 {
		t.Fatalf("clean SHOWPLAN connection was discarded: closed=%d", connector.closed)
	}
}

func TestExplainStructuredDiscardsWhenShowplanCleanupFails(t *testing.T) {
	connector := &previewConnector{
		planValues: [][]driver.Value{{"plan"}},
		cleanupErr: errFakeCleanup{},
	}
	installExplainConnector(t, connector)
	_, err := New().ExplainStructured(context.Background(), poolTarget("demo"),
		core.Secrets{"password": "p"}, "SELECT 1")
	if err == nil {
		t.Fatal("cleanup failure was ignored")
	}
	if connector.closed == 0 {
		t.Fatal("connection with SHOWPLAN_ALL left enabled was returned to pool")
	}
}

type errFakeCleanup struct{}

func (errFakeCleanup) Error() string { return "cleanup failed" }
