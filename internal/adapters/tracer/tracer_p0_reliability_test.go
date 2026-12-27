package tracer

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func p0SeqRingXML(seqs ...int) string {
	var b strings.Builder
	b.WriteString(`<RingBufferTarget truncated="0">`)
	for _, seq := range seqs {
		fmt.Fprintf(&b, `<event name="sql_batch_completed" package="sqlserver" timestamp="2026-12-12T02:30:00.123Z">
  <data name="duration"><value>250000</value></data>
  <data name="logical_reads"><value>10</value></data>
  <action name="sql_text"><value>SELECT %d</value></action>
  <action name="client_app_name"><value>WardApp.exe</value></action>
  <action name="session_id"><value>57</value></action>
  <action name="event_sequence" package="package0"><value>%d</value></action>
</event>`, seq, seq)
	}
	b.WriteString(`</RingBufferTarget>`)
	return b.String()
}

func TestMSSQLSessionDDLErrorReportedEventSequenceAndMaxSize(t *testing.T) {
	ddl := BuildMSSQLSessionDDL(MSSQLConfig{SessionName: "OpsTool_Trace_P0", AppName: "OpsTool"})
	for _, want := range []string{"sqlserver.error_reported", "severity] >= 11", "package0.event_sequence"} {
		if !strings.Contains(ddl, want) {
			t.Fatalf("DDL missing %q", want)
		}
	}
	if strings.Contains(ddl, "MAX_EVENT_SIZE") {
		t.Fatal("MaxEventSizeKB=0 should keep original WITH form")
	}
	ddl = BuildMSSQLSessionDDL(MSSQLConfig{SessionName: "OpsTool_Trace_P0", AppName: "OpsTool", MaxEventSizeKB: 256})
	if !strings.Contains(ddl, "MAX_EVENT_SIZE = 256 KB") {
		t.Fatalf("DDL missing MAX_EVENT_SIZE: %s", ddl)
	}
	if strings.Count(ddl, "sqlserver.error_reported") != 1 {
		t.Fatalf("error_reported should be subscribed once: %d", strings.Count(ddl, "sqlserver.error_reported"))
	}
}

func TestMSSQLDedupPrefersEventSequenceAndFallbackDuration(t *testing.T) {
	cfg := MSSQLConfig{SessionName: "OpsTool_Trace_seq", AppName: "OpsTool"}
	e := NewMSSQLEngine(&fakeRunner{}, core.Target{}, core.Secrets{}, cfg)
	at := time.Date(2026, 12, 12, 2, 30, 0, 123000000, time.UTC)
	base := TraceEvent{Kind: KindBatch, At: at, SPID: 57, SQL: "SELECT 1", DurationMS: 12}
	a, b := base, base
	a.Raw = map[string]string{"event_sequence": "101"}
	b.Raw = map[string]string{"event_sequence": "102"}
	dup := a
	got := e.dedup([]TraceEvent{a, b, dup})
	if len(got) != 2 {
		t.Fatalf("distinct sequence should both be kept, duplicate dropped: got %d", len(got))
	}
	if got[0].ID == "" || got[1].ID == "" {
		t.Fatal("dedup did not assign IDs")
	}
	e2 := NewMSSQLEngine(&fakeRunner{}, core.Target{}, core.Secrets{}, cfg)
	c, d := base, base
	c.DurationMS, d.DurationMS = 11, 22
	if got := e2.dedup([]TraceEvent{c, d}); len(got) != 2 {
		t.Fatalf("fallback dedup must include DurationMS: got %d", len(got))
	}
}

func TestMSSQLParseRingBufferAfterSequence(t *testing.T) {
	cfg := MSSQLConfig{AppName: "OpsTool"}
	raw := p0SeqRingXML(10, 11, 12)
	all, maxSeq := parseRingBufferAfter(raw, cfg, 0)
	if len(all) != 3 || maxSeq != 12 {
		t.Fatalf("full parse len=%d max=%d", len(all), maxSeq)
	}
	none, maxSeq2 := parseRingBufferAfter(raw, cfg, 12)
	if len(none) != 0 || maxSeq2 != 12 {
		t.Fatalf("minSeq=12 should skip all: len=%d max=%d", len(none), maxSeq2)
	}
	tail, _ := parseRingBufferAfter(raw, cfg, 11)
	if len(tail) != 1 || !strings.Contains(tail[0].SQL, "12") || tail[0].Raw["event_sequence"] != "12" {
		t.Fatalf("minSeq=11 tail=%+v", tail)
	}

}

func TestMSSQLPollXEventsIncrementalAndSessionReset(t *testing.T) {
	raw := p0SeqRingXML(10, 11, 12)
	r := &fakeRunner{rows: map[string][][]string{"ring_buffer": {{raw}}}}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{AppName: "OpsTool", SessionName: "OpsTool_Trace_seq"})
	e.mode = ModeXEvents
	e.running = true
	got, err := e.Poll(context.Background())
	if err != nil || len(got) != 3 {
		t.Fatalf("first incremental poll len=%d err=%v", len(got), err)
	}
	if e.lastEventSeq != 12 {
		t.Fatalf("lastEventSeq=%d want12", e.lastEventSeq)
	}
	if got2, err := e.Poll(context.Background()); err != nil || len(got2) != 0 {
		t.Fatalf("duplicate raw poll len=%d err=%v", len(got2), err)
	}
	// Server-side session rebuild: maxSeq falls below cursor -> reset and full rescan.
	e.lastEventSeq = 999
	got3, err := e.Poll(context.Background())
	if err != nil || len(got3) != 3 || e.lastEventSeq != 12 {
		t.Fatalf("reset rescan len=%d last=%d err=%v", len(got3), e.lastEventSeq, err)
	}
}

func TestWriteCSVFormulaInjectionSanitizedAndNumericUntouched(t *testing.T) {
	ev := TraceEvent{
		At: time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC), Engine: EngineMSSQL, Kind: KindBatch,
		DurationMS: -1, SPID: -1, ClientPID: 7,
		Database: "=CMD|' /C calc'!A0", Schema: "+SUM(1,1)", ClientHost: "@foo", AppName: "-1+2",
		Login: "=login", SQLID: "@sqlid", WaitType: "+wait", Blocker: "-blocker", SQL: "=1+1",
		Raw: map[string]string{"result": "+result", "message": "@message"},
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, []TraceEvent{ev}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d", len(rows))
	}
	head := rows[0]
	get := func(name string) string {
		for i, h := range head {
			if h == name {
				return rows[1][i]
			}
		}
		return ""
	}
	for _, name := range []string{"数据库", "Schema", "客户端主机", "应用/Module", "登录名", "SQL_ID", "等待类型", "SQL", "执行结果", "错误代码"} {
		got := get(name)
		if got == "" || got[0] != '\'' {
			t.Fatalf("free text column %s not sanitized: %q", name, got)
		}
	}
	if get("耗时(ms)") != "-1" {
		t.Fatalf("numeric DurationMS quoted/changed: %q", get("耗时(ms)"))
	}
	if got := get("SPID/SID"); got != "-1" || strings.HasPrefix(got, "'") {
		t.Fatalf("numeric SPID/SID changed: %q", got)
	}
	if !strings.Contains(get("阻塞链"), "'") {
		t.Fatal("Blocker not sanitized")
	}
}

func TestWriteCSVWithOptionsRedactsSQLWithoutMutatingSource(t *testing.T) {
	// 整份 CSV 都要检查字面量 "42"，避免当前时间的秒或毫秒碰巧命中。
	ev := TraceEvent{ID: "e1", At: time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC), Engine: EngineMSSQL, Kind: KindBatch,
		SQL: "SELECT * FROM Users WHERE id=42 AND name='alice'", Params: []Param{{Name: "id", Value: "42"}},
		Raw: map[string]string{"message": "echo alice", "sql_text": "SELECT * FROM Users WHERE id=42 AND name='alice'", "error_number": "208"}}
	origSQL := ev.SQL
	origParams := len(ev.Params)
	origMsg := ev.Raw["message"]
	var buf bytes.Buffer
	if err := WriteCSVWithOptions(&buf, []TraceEvent{ev}, ExportOptions{RedactSQL: true}); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if strings.Contains(text, "alice") || strings.Contains(text, "42") {
		t.Fatalf("redacted CSV leaked literal: %s", text)
	}
	if !strings.Contains(text, Normalize(ev.SQL)) {
		t.Fatalf("redacted CSV missing normalized SQL %q", Normalize(ev.SQL))
	}
	if ev.SQL != origSQL || len(ev.Params) != origParams || ev.Raw["message"] != origMsg {
		t.Fatal("redact export mutated source event")
	}
	red := RedactEventsForExport([]TraceEvent{ev})
	if len(red) != 1 || red[0].SQL != Normalize(origSQL) || red[0].Params != nil || red[0].Raw["message"] != "" || red[0].Raw["error_number"] != "208" {
		t.Fatalf("redacted copy wrong: %+v", red[0])
	}
}

func TestSaveSnapshotWithOptionsRedacted(t *testing.T) {
	dir := t.TempDir()
	ev := TraceEvent{ID: "e1", SQL: "SELECT * FROM t WHERE token='secret-value'", Params: []Param{{Name: "token", Value: "secret-value"}}}
	path, err := SaveSnapshotWithOptions(dir, SnapshotMeta{Name: "red"}, []TraceEvent{ev}, ExportOptions{RedactSQL: true})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Meta.Redacted || len(snap.Events) != 1 || snap.Events[0].Params != nil || strings.Contains(snap.Events[0].SQL, "secret-value") || snap.Events[0].SQL != Normalize(ev.SQL) {
		t.Fatalf("redacted snapshot wrong: %+v", snap)
	}
	if ev.SQL == Normalize(ev.SQL) || ev.Params == nil {
		t.Fatal("source event mutated")
	}
	if got := snap.Events[0].SQL; strings.Contains(got, "secret-value") {
		t.Fatal("snapshot leaked literal")
	}
}

func TestRedactedExportDropsNestedStatementCopies(t *testing.T) {
	ev := TraceEvent{SQL: "SELECT 'secret'", Fingerprint: "secret", Deadlock: &DeadlockChain{Victim: DeadlockVictim{Query: "secret"}}, Raw: map[string]string{"report": "secret", "error_number": "208"}}
	got := RedactEventsForExport([]TraceEvent{ev})[0]
	if got.Fingerprint != "" || got.Deadlock != nil || got.Raw["report"] != "" || got.Raw["error_number"] != "208" {
		t.Fatal("unexpected raw data in redacted snapshot")
	}
	if ev.Deadlock.Victim.Query != "secret" || ev.Raw["report"] != "secret" {
		t.Fatal("source mutated")
	}
}
