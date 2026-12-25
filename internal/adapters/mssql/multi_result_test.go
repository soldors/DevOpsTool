package mssql

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestRunQueryMultipleResultSets(t *testing.T) {
	connector := &previewConnector{
		columns: []string{"id", "name"}, types: []string{"bigint", "nvarchar"},
		values: [][]driver.Value{{int64(1), "第一行"}, {int64(2), "second"}},
		nextSets: []previewResultSet{
			{columns: []string{"total"}, types: []string{"int"}, values: [][]driver.Value{{int64(5)}}},
			{columns: []string{"flag", "note"}, types: []string{"bit", "nvarchar"}, values: [][]driver.Value{{true, "最后"}}},
		},
	}
	installQueryConnector(t, connector)
	snap, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT 1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 2 || snap.ReadRows != 2 || len(snap.Columns) != 2 || snap.Columns[1].Name != "name" {
		t.Fatalf("first set wrong: cols=%v rows=%d read=%d", snap.Columns, len(snap.Rows), snap.ReadRows)
	}
	if len(snap.AdditionalSets) != 2 {
		t.Fatalf("additional sets=%d want 2", len(snap.AdditionalSets))
	}
	if got := snap.AdditionalSets[0]; len(got.Columns) != 1 || got.Columns[0].Name != "total" ||
		len(got.Rows) != 1 || got.ReadRows != 1 || got.Rows[0][0].Text != "5" {
		t.Fatalf("second set wrong: %+v", got)
	}
	if got := snap.AdditionalSets[1]; len(got.Columns) != 2 || got.Columns[0].Name != "flag" ||
		len(got.Rows) != 1 || got.Rows[0][1].Text != "最后" {
		t.Fatalf("third set wrong: %+v", got)
	}
}

func TestRunQueryMultipleResultSetsCapturesServerMessages(t *testing.T) {
	connector := &previewConnector{
		columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}},
		notices: []string{"PRINT: 你好 secret-value", "SQL Server 信息消息"},
	}
	installQueryConnector(t, connector)
	snap, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"secret": "secret-value"}, "SELECT 1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Messages) != 2 || strings.Contains(strings.Join(snap.Messages, "|"), "secret-value") {
		t.Fatalf("server messages not captured/sanitized: %q", snap.Messages)
	}
	if snap.Messages[1] != "SQL Server 信息消息" {
		t.Fatalf("server message texts: %q", snap.Messages)
	}
}

func TestRunQueryMultipleResultSetsRespectPerSetLimit(t *testing.T) {
	connector := &previewConnector{
		columns: []string{"id"}, types: []string{"bigint"},
		values: [][]driver.Value{{int64(1)}, {int64(2)}, {int64(3)}},
		nextSets: []previewResultSet{
			{columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}, {int64(2)}, {int64(3)}, {int64(4)}}},
			{columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}},
		},
	}
	installQueryConnector(t, connector)
	snap, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT 1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.AdditionalSets) != 2 {
		t.Fatalf("row limit must apply per set, additional=%d", len(snap.AdditionalSets))
	}
	if len(snap.Rows) != 2 || !snap.Truncated || snap.AdditionalSets[0].ReadRows != 2 || !snap.AdditionalSets[0].Truncated ||
		snap.AdditionalSets[1].ReadRows != 1 {
		t.Fatalf("per-set limit wrong: first=%d add0=%d/%v add1=%d", len(snap.Rows), snap.AdditionalSets[0].ReadRows,
			snap.AdditionalSets[0].Truncated, snap.AdditionalSets[1].ReadRows)
	}
}

func TestRunQueryMultipleResultSetsCapAndSharedByteBudget(t *testing.T) {
	// maxResultSets cap: first set + 16 more = 17 offered, only 16 collected.
	next := make([]previewResultSet, 16)
	for i := range next {
		next[i] = previewResultSet{columns: []string{"n"}, types: []string{"int"}, values: [][]driver.Value{{int64(i)}}}
	}
	connector := &previewConnector{columns: []string{"n"}, types: []string{"int"}, values: [][]driver.Value{{int64(-1)}}, nextSets: next}
	installQueryConnector(t, connector)
	snap, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT 1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.AdditionalSets) != maxResultSets-1 || !snap.Truncated || !strings.Contains(snap.Notice, "结果集数量") {
		t.Fatalf("max-result-set cap wrong: add=%d truncated=%v notice=%q", len(snap.AdditionalSets), snap.Truncated, snap.Notice)
	}

	// Shared byte budget spans sets: the second set must stop using the same budget.
	closePools()
	big := strings.Repeat("x", 600*1024)
	budget := &previewConnector{
		columns: []string{"v"}, types: []string{"nvarchar"}, values: [][]driver.Value{{big}},
		nextSets: []previewResultSet{{columns: []string{"v"}, types: []string{"nvarchar"}, values: [][]driver.Value{{big}}}},
	}
	installQueryConnector(t, budget)
	snap, err = New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT 1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Truncated || len(snap.AdditionalSets) != 1 || len(snap.AdditionalSets[0].Rows) != 0 || !strings.Contains(snap.Notice, "总字节上限") {
		t.Fatalf("shared byte budget wrong: add=%d rows=%d truncated=%v notice=%q", len(snap.AdditionalSets),
			len(snap.AdditionalSets[0].Rows), snap.Truncated, snap.Notice)
	}
	total := textSnapshotBytes(snap)
	for _, set := range snap.AdditionalSets {
		for _, col := range set.Columns {
			total += len(col.Name)
		}
		for _, row := range set.Rows {
			for _, cell := range row {
				total += len(cell.Text)
				if raw, ok := cell.Value.([]byte); ok {
					total += len(raw)
				}
			}
		}
	}
	if total > core.TextQueryByteLimit+64 {
		t.Fatalf("shared byte budget exceeded: %d", total)
	}
}
