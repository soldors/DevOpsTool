package tracer

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// fakeRunner 是 Runner 的测试替身：按 SQL 片段返回预置结果。
type fakeRunner struct {
	queries  []string
	execs    []string
	rows     map[string][][]string // 片段 → 行
	execErr  error
	queryErr error
	onExec   func(sql string)
}

func (f *fakeRunner) StreamQuery(ctx context.Context, t core.Target, s core.Secrets, sql string,
	fn func(cols []string, row []string) error) (int, error) {
	f.queries = append(f.queries, sql)
	if f.queryErr != nil {
		return 0, f.queryErr
	}
	count := 0
	for frag, rows := range f.rows {
		if !strings.Contains(sql, frag) {
			continue
		}
		for _, row := range rows {
			if err := fn(nil, row); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

func (f *fakeRunner) Exec(ctx context.Context, t core.Target, s core.Secrets, sql string) error {
	f.execs = append(f.execs, sql)
	if f.onExec != nil {
		f.onExec(sql)
	}
	return f.execErr
}

func (f *fakeRunner) lastExec() string {
	if len(f.execs) == 0 {
		return ""
	}
	return f.execs[len(f.execs)-1]
}

// ---------- SQL Server：DDL / 清理 / 防注入 ----------

func TestMSSQLSessionDDLBuildsAndCleans(t *testing.T) {
	cfg := MSSQLConfig{SessionName: "OpsTool_Trace_1", Interval: 500 * time.Millisecond, AppName: "OpsTool"}
	ddl := BuildMSSQLSessionDDL(cfg)
	for _, want := range []string{
		"CREATE EVENT SESSION [OpsTool_Trace_1] ON SERVER",
		"sqlserver.sql_batch_completed",
		"sqlserver.rpc_completed",
		"sqlserver.attention",
		"sqlserver.blocked_process_report",
		"sqlserver.xml_deadlock_report",
		"package0.ring_buffer",
		"STARTUP_STATE = OFF",
		"client_app_name <> N'OpsTool'", // 自身防回环
		"ALTER EVENT SESSION [OpsTool_Trace_1] ON SERVER STATE = START",
		"DROP EVENT SESSION [OpsTool_Trace_1] ON SERVER",
	} {
		if !strings.Contains(ddl, want) {
			t.Fatalf("DDL 缺少片段 %q\n%s", want, ddl)
		}
	}
	// rpc 取 collect_statement，batch 取 collect_batch_text。
	if !strings.Contains(ddl, "sql_batch_completed(SET collect_batch_text = (1)") {
		t.Fatal("batch 事件未采集 batch_text")
	}
	if !strings.Contains(ddl, "rpc_completed(SET collect_statement = (1)") {
		t.Fatal("rpc 事件未采集 statement")
	}
	drop := BuildMSSQLDropDDL("OpsTool_Trace_1")
	if !strings.Contains(drop, "DROP EVENT SESSION [OpsTool_Trace_1] ON SERVER") ||
		!strings.Contains(drop, "STATE = STOP") {
		t.Fatalf("清理语句不完整: %s", drop)
	}
	// 会话名注入必须被白名单挡掉。
	evil := BuildMSSQLSessionDDL(MSSQLConfig{SessionName: "bad]; DROP EVENT SESSION x --"})
	if strings.Contains(evil, "DROP EVENT SESSION x") {
		t.Fatalf("会话名注入未被拦截:\n%s", evil)
	}
	if !strings.Contains(evil, "OpsTool_Trace") {
		t.Fatal("非法会话名未回落到安全默认名")
	}
}

func TestMSSQLRingQueryAndDMV(t *testing.T) {
	q := BuildMSSQLRingQuery("OpsTool_Trace_1")
	if !strings.Contains(q, "sys.dm_xe_session_targets") || !strings.Contains(q, "CAST(t.target_data AS nvarchar(max))") {
		t.Fatalf("ring 查询异常: %s", q)
	}
	dmv := BuildMSSQLDMVQuery(MSSQLConfig{AppName: "OpsTool"})
	for _, want := range []string{"sys.dm_exec_requests", "sys.dm_exec_sql_text", "total_elapsed_time", "client_app_name", "<> @@SPID"} {
		if want == "client_app_name" {
			continue // DMV 用 program_name 过滤
		}
		if !strings.Contains(dmv, want) {
			t.Fatalf("DMV 查询缺少 %q", want)
		}
	}
	if !strings.Contains(dmv, "program_name") {
		t.Fatal("DMV 查询缺少自身应用名过滤")
	}
}

// ---------- SQL Server：XML 解析 ----------

const sampleRingXML = `<RingBufferTarget truncated="0" eventCount="4">
  <event name="sql_batch_completed" package="sqlserver" timestamp="2026-12-12T02:30:00.123Z">
    <data name="duration"><value>250000</value></data>
    <data name="cpu_time"><value>12000</value></data>
    <data name="logical_reads"><value>6001</value></data>
    <data name="physical_reads"><value>12</value></data>
    <data name="writes"><value>3</value></data>
    <data name="row_count"><value>7</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="client_hostname"><value>DEV-01</value></action>
    <action name="database_name"><value>Orders</value></action>
    <action name="session_id"><value>57</value></action>
    <action name="username"><value>his_user</value></action>
    <action name="sql_text"><value>SELECT * FROM Orders</value></action>
  </event>
  <event name="rpc_completed" package="sqlserver" timestamp="2026-12-12T02:30:01.000Z">
    <data name="duration"><value>1000</value></data>
    <data name="statement"><value>exec proc_x @P1 = '9'</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="sql_text"><value>(@P1 varchar(6))exec proc_x @P1</value></action>
    <action name="session_id"><value>58</value></action>
  </event>
  <event name="error_reported" package="sqlserver" timestamp="2026-12-12T02:30:02.000Z">
    <data name="severity"><value>16</value></data>
    <data name="message"><value>Invalid object name 'x'</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="session_id"><value>59</value></action>
  </event>
  <event name="xml_deadlock_report" package="sqlserver" timestamp="2026-12-12T02:30:03.000Z">
    <data name="xml_report"><value>&lt;deadlock&gt;&lt;victim-list&gt;&lt;victimProcess id="process1"/&gt;&lt;/victim-list&gt;&lt;process-list&gt;&lt;process id="process1" spid="54" waitresource="KEY: 7:1" lockmode="X" loginname="svc_a" hostname="APP-01" currentdbname="Orders"&gt;&lt;inputbuf&gt;UPDATE a SET x=1&lt;/inputbuf&gt;&lt;/process&gt;&lt;process id="process2" spid="55" lockmode="X" loginname="svc_b" hostname="APP-02"&gt;&lt;inputbuf&gt;UPDATE b SET y=2&lt;/inputbuf&gt;&lt;/process&gt;&lt;/process-list&gt;&lt;resource-list&gt;&lt;keylock objectname="a" indexname="pk_a"&gt;&lt;owner-list&gt;&lt;owner id="process2" mode="X"/&gt;&lt;/owner-list&gt;&lt;waiter-list&gt;&lt;waiter id="process1" mode="X"/&gt;&lt;/waiter-list&gt;&lt;/keylock&gt;&lt;/resource-list&gt;&lt;/deadlock&gt;</value></data>
  </event>
</RingBufferTarget>`

func TestParseRingBufferEvents(t *testing.T) {
	events := ParseRingBuffer(sampleRingXML, MSSQLConfig{AppName: "OpsTool"})
	if len(events) != 4 {
		t.Fatalf("解析事件数=%d want 4", len(events))
	}
	batch := events[0]
	if batch.Kind != KindBatch || batch.DurationMS != 250 || batch.CPUMS != 12 {
		t.Fatalf("batch 字段异常: kind=%v dur=%v cpu=%v", batch.Kind, batch.DurationMS, batch.CPUMS)
	}
	if batch.LogicalReads != 6001 || batch.PhysicalReads != 12 || batch.Writes != 3 || batch.RowCount != 7 {
		t.Fatalf("batch IO 字段异常: %+v", batch)
	}
	if batch.SPID != 57 || batch.Database != "Orders" || batch.AppName != "WardApp.exe" || batch.Login != "his_user" {
		t.Fatalf("batch 上下文异常: %+v", batch)
	}
	if batch.SQL != "SELECT * FROM Orders" {
		t.Fatalf("batch SQL=%q", batch.SQL)
	}
	// RPC 必须优先取 statement（可执行实参文本），而不是模板 sql_text。
	rpc := events[1]
	if rpc.Kind != KindRPC || rpc.SQL != "exec proc_x @P1 = '9'" {
		t.Fatalf("rpc SQL 取值错误: kind=%v sql=%q", rpc.Kind, rpc.SQL)
	}
	errEv := events[2]
	if errEv.Kind != KindError || !errEv.Error {
		t.Fatalf("error 事件标记错误: %+v", errEv)
	}
	dead := events[3]
	if dead.Kind != KindDeadlock || dead.Deadlock == nil {
		t.Fatalf("死锁未解析: %+v", dead)
	}
	if dead.Deadlock.Victim.SPID != 54 {
		t.Fatalf("死锁受害者 SPID=%d want 54", dead.Deadlock.Victim.SPID)
	}
	if len(dead.Deadlock.Cycle) == 0 {
		t.Fatalf("死锁阻塞环为空: %+v", dead.Deadlock)
	}
	if dead.Deadlock.Resource != "a (pk_a)" {
		t.Fatalf("死锁资源=%q", dead.Deadlock.Resource)
	}
}

func TestMSSQLDedupByIdenticalEvent(t *testing.T) {
	cfg := MSSQLConfig{SessionName: "OpsTool_Trace_test", AppName: "OpsTool", Interval: time.Millisecond}
	r := &fakeRunner{rows: map[string][][]string{"ring_buffer": {{sampleRingXML}}}}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, cfg)
	e.mode = ModeXEvents
	e.running = true
	first, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 4 {
		t.Fatalf("首次 Poll=%d want 4", len(first))
	}
	second, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 {
		t.Fatalf("相同 ring_buffer 二次 Poll 应为 0，实得 %d", len(second))
	}
}

func TestMSSQLSelfAppFiltered(t *testing.T) {
	xml := `<RingBufferTarget><event name="sql_batch_completed" timestamp="2026-12-12T02:30:00Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_app_name"><value>OpsTool</value></action>
    <action name="sql_text"><value>SELECT 1</value></action>
  </event></RingBufferTarget>`
	r := &fakeRunner{rows: map[string][][]string{"ring_buffer": {{xml}}}}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{AppName: "OpsTool", Interval: time.Millisecond})
	e.running = true
	got, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("自身应用事件未被过滤: %+v", got)
	}
}

func TestMSSQLPermissionFallbackToDMV(t *testing.T) {
	r := &fakeRunner{execErr: errors.New("mssql: 15247: User does not have permission to perform this action.")}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{SessionName: "OpsTool_Trace_p", AppName: "OpsTool"})
	if err := e.Start(context.Background()); err != nil {
		t.Fatalf("权限不足应降级而非报错: %v", err)
	}
	if e.Mode() != ModeDMV {
		t.Fatalf("未降级到 DMV，mode=%v", e.Mode())
	}
	if !strings.Contains(e.Notice(), "ALTER ANY EVENT SESSION") {
		t.Fatalf("降级说明不清晰: %q", e.Notice())
	}
	// 降级后必须清理半成品会话，不能在服务端留垃圾。
	foundDrop := false
	for _, sql := range r.execs {
		if strings.Contains(sql, "DROP EVENT SESSION") {
			foundDrop = true
		}
	}
	if !foundDrop {
		t.Fatalf("降级时未清理服务端会话: %v", r.execs)
	}
}

func TestMSSQLStopAlwaysDrops(t *testing.T) {
	r := &fakeRunner{}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{SessionName: "OpsTool_Trace_s", AppName: "OpsTool"})
	e.running = true
	if err := e.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.lastExec(), "DROP EVENT SESSION") {
		t.Fatalf("停止时未执行 DROP: %v", r.execs)
	}
}

// ---------- Oracle：增量差值 ----------

func oracleSQLRowFor(inst, child, exec, elapsedUS, cpuUS, gets int64, sqlID string) []string {
	return []string{
		itoa(inst), sqlID, itoa(child), "12345",
		itoa(exec), itoa(elapsedUS), itoa(cpuUS), "0",
		itoa(gets), "10", "5", "3",
		"2026-12-12 02:30:00", "SQL Developer", "", "orcl",
		"HR", "hr_user", "APP-01", "/* opstool_tracer */ SELECT * FROM employees WHERE id = :1",
	}
}

func TestOracleSQLDiffFirstPollIsBaseline(t *testing.T) {
	r := &fakeRunner{rows: map[string][][]string{"FROM v$sql": {oracleSQLRowFor(0, 0, 100, 500000, 100000, 900, "abc123")}}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{Marker: "opstool_tracer", Interval: time.Millisecond})
	e.useV = true
	e.Start(context.Background())
	got, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("首次采样应只建基线，实得 %d 条事件", len(got))
	}
}

func TestOracleSQLDiffSecondPollEmitsDelta(t *testing.T) {
	row1 := oracleSQLRowFor(0, 0, 100, 500000, 100000, 900, "abc123")
	row2 := oracleSQLRowFor(0, 0, 103, 800000, 160000, 1500, "abc123")
	r := &fakeRunner{rows: map[string][][]string{"FROM v$sql": {row1}}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{Marker: "opstool_tracer", Interval: time.Millisecond})
	e.useV = true
	e.Start(context.Background()) // 建基线（内部已 Poll 一次）
	r.rows["FROM v$sql"] = [][]string{row2}
	got, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("增量事件数=%d want 1", len(got))
	}
	ev := got[0]
	// executions 100→103 = +3；elapsed 500000→800000µs = +300ms。
	if ev.DurationMS != 300 {
		t.Fatalf("增量耗时=%vms want 300", ev.DurationMS)
	}
	if ev.CPUMS != 60 {
		t.Fatalf("增量 CPU=%vms want 60", ev.CPUMS)
	}
	if ev.BufferGets != 600 || ev.DiskReads != 0 {
		t.Fatalf("增量 IO 异常: gets=%d reads=%d", ev.BufferGets, ev.DiskReads)
	}
	if ev.SQLID != "abc123" || ev.Engine != EngineOracle {
		t.Fatalf("事件标识异常: %+v", ev)
	}
	// 同样的快照再拉一次：零增量，不得重复上报。
	again, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("零增量却重复上报 %d 条", len(again))
	}
}

func TestOracleLongRunningSingleExecution(t *testing.T) {
	base := oracleSQLRowFor(0, 0, 10, 1000000, 200000, 100, "long1")
	r := &fakeRunner{rows: map[string][][]string{"FROM v$sql": {base}}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{Marker: "opstool_tracer", Interval: time.Millisecond})
	e.useV = true
	e.Start(context.Background())
	// executions 不变，elapsed 继续涨（单次长执行中）。
	r.rows["FROM v$sql"] = [][]string{oracleSQLRowFor(0, 0, 10, 1500000, 220000, 120, "long1")}
	got, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("长执行事件数=%d want 1", len(got))
	}
	if !got[0].Slow {
		t.Fatal("长执行应标记为慢查询")
	}
}

func TestOraclePermissionHint(t *testing.T) {
	r := &fakeRunner{queryErr: errors.New("ORA-00942: table or view does not exist")}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{Marker: "opstool_tracer"})
	e.running = true
	if _, err := e.Poll(context.Background()); err == nil {
		t.Fatal("权限错误应返回错误")
	}
	if !strings.Contains(e.Notice(), "GRANT SELECT ON SYS.V_$SQL") {
		t.Fatalf("权限提示不清晰: %q", e.Notice())
	}
}

func TestOracleQuerySelfExclusion(t *testing.T) {
	q := BuildOracleSQLQuery(OracleConfig{Marker: "opstool_tracer"}, false)
	for _, want := range []string{
		"/* opstool_tracer */",
		"gv$sql",
		"NOT LIKE UPPER('opstool_tracer')",
		"NOT LIKE '%/* opstool_tracer */%'",
		"executions > 0",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("V$SQL 查询缺少 %q\n%s", want, q)
		}
	}
	sq := BuildOracleSessionQuery(OracleConfig{Marker: "opstool_tracer"}, true, 123)
	if !strings.Contains(sq, "s.sid <> 123") || !strings.Contains(sq, "v$session") {
		t.Fatalf("会话查询自排除异常:\n%s", sq)
	}
}

func TestOracleBindParse(t *testing.T) {
	rows := [][]string{
		{"abc123", "0", "P_USER_ID", "1", "2", "NUMBER", "10086"},
		{"abc123", "0", "P_NAME", "2", "1", "", "alice"},
		{"abc123", "0", "", "3", "12", "DATE", "2026-12-12 02:37:04"},
		{"abc123", "0", "RETURN", "0", "2", "NUMBER", "0"}, // position 0 必须过滤
	}
	params := parseOracleBindRows(rows)
	if len(params) != 3 {
		t.Fatalf("绑定参数数=%d want 3（position=0 应过滤）", len(params))
	}
	if params[0].Name != "P_USER_ID" || params[0].Type != "NUMBER" || params[0].Value != "10086" {
		t.Fatalf("数值绑定异常: %+v", params[0])
	}
	if params[1].Type != "VARCHAR2" {
		t.Fatalf("datatype_string 为空时应回退类型名，实得 %q", params[1].Type)
	}
	if !strings.HasPrefix(params[1].Value, "\"") {
		t.Fatalf("字符串绑定应加引号: %q", params[1].Value)
	}
	if params[2].Type != "DATE" {
		t.Fatalf("DATE 类型=%q", params[2].Type)
	}
	if OracleDataTypeName(180) != "TIMESTAMP" || !strings.HasPrefix(OracleDataTypeName(999), "TYPE_") {
		t.Fatal("类型码映射异常")
	}
}

func TestOracleBlockerChain(t *testing.T) {
	rows := []oracleSessionRow{
		{sid: 11, username: "hr", module: "Job", machine: "APP-01", blockSID: 0},
		{sid: 12, username: "hr", module: "Job", machine: "APP-02", blockSID: 11, waitEvent: "enq: TX - row lock contention", secondsWait: 12},
	}
	chains := BuildBlockerChains(rows)
	if len(chains) != 1 {
		t.Fatalf("阻塞链=%d want 1: %v", len(chains), chains)
	}
	if !strings.Contains(chains[0], "SID 11") || !strings.Contains(chains[0], "SID 12") {
		t.Fatalf("阻塞链内容异常: %q", chains[0])
	}
}

// ---------- 通用：指纹 / TopSQL / 过滤 / 环形缓冲 ----------

func TestNormalizeFingerprint(t *testing.T) {
	a := Normalize("SELECT * FROM users WHERE id = 42 AND name = 'alice'")
	b := Normalize("select * from users where id = 7 and name = 'bob'")
	if a != b {
		t.Fatalf("归一化不一致:\n%q\n%q", a, b)
	}
	if !strings.Contains(a, "?") {
		t.Fatalf("字面量未被占位: %q", a)
	}
	in1 := Normalize("SELECT * FROM t WHERE id IN (1, 2, 3)")
	in2 := Normalize("SELECT * FROM t WHERE id IN (9)")
	if in1 != in2 {
		t.Fatalf("IN 列表未归一:\n%q\n%q", in1, in2)
	}
	if got := Normalize("SELECT 1 -- comment\n"); strings.Contains(got, "comment") {
		t.Fatalf("行注释未剔除: %q", got)
	}
}

func TestTopSQLAggregationOrdering(t *testing.T) {
	now := time.Now()
	events := []TraceEvent{
		{SQL: "SELECT * FROM a WHERE id=1", DurationMS: 100, At: now},
		{SQL: "SELECT * FROM a WHERE id=2", DurationMS: 300, At: now},
		{SQL: "SELECT * FROM b WHERE id=3", DurationMS: 50, At: now},
		{SQL: "SELECT * FROM b WHERE id=4", DurationMS: 50, At: now, Error: true},
	}
	top := AggregateTopSQL(events)
	if len(top) != 2 {
		t.Fatalf("指纹聚合数=%d want 2", len(top))
	}
	if top[0].TotalMS != 400 || top[0].Calls != 2 || top[0].AvgMS() != 200 {
		t.Fatalf("TopSQL[0] 统计异常: %+v", top[0])
	}
	if top[1].TotalMS != 100 || top[1].Errors != 1 {
		t.Fatalf("TopSQL[1] 统计异常: %+v", top[1])
	}
}

func TestFilterSpecMatch(t *testing.T) {
	ev := TraceEvent{SQL: "SELECT * FROM orders", Database: "Orders", DurationMS: 800, SPID: 57}
	if !(FilterSpec{}).Match(ev) {
		t.Fatal("空过滤应全部命中")
	}
	if (FilterSpec{MinDurationMS: 1000}).Match(ev) {
		t.Fatal("耗时阈值未生效")
	}
	if !(FilterSpec{Keyword: "ORDERS"}).Match(ev) {
		t.Fatal("关键字应大小写不敏感")
	}
	if (FilterSpec{Keyword: "missing"}).Match(ev) {
		t.Fatal("不命中关键字却通过")
	}
	if (FilterSpec{SlowOnly: true, SlowMS: 500}).Match(TraceEvent{DurationMS: 10}) {
		t.Fatal("仅慢查询过滤失效")
	}
	if (FilterSpec{ErrorOnly: true}).Match(ev) {
		t.Fatal("仅异常过滤失效")
	}
	if !(FilterSpec{SlowOnly: true, SlowMS: 500}).Match(ev) {
		t.Fatal("慢查询应命中")
	}
	if (FilterSpec{ExcludeSystem: true}).Match(TraceEvent{Database: "tempdb"}) {
		t.Fatal("系统库未被视为噪音")
	}
}

func TestRingCapacityEviction(t *testing.T) {
	r := NewRing(3)
	for i := 0; i < 5; i++ {
		r.Append(TraceEvent{ID: itoa(int64(i))})
	}
	snap := r.Snapshot()
	if len(snap) != 3 {
		t.Fatalf("容量=%d want 3", len(snap))
	}
	if snap[0].ID != "2" || snap[2].ID != "4" {
		t.Fatalf("淘汰的不是最旧记录: %+v", snap)
	}
	if r.Total() != 5 {
		t.Fatalf("累计计数=%d want 5", r.Total())
	}
	r.Clear()
	if r.Len() != 0 || r.Total() != 0 {
		t.Fatal("清空失败")
	}
}

func TestSnapshotSaveLoadAndCSV(t *testing.T) {
	dir := t.TempDir()
	events := []TraceEvent{{
		ID: "1", Engine: EngineMSSQL, Kind: KindBatch, At: time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC),
		DurationMS: 250, CPUMS: 12, LogicalReads: 6001, Database: "Orders", SPID: 57,
		ClientHost: "DEV-01", AppName: "WardApp.exe", Login: "his_user",
		SQL: "SELECT * FROM Orders", Error: false,
	}}
	path, err := SaveSnapshot(dir, SnapshotMeta{Name: "worker", Engine: EngineMSSQL, Mode: ModeXEvents, Host: "10.0.0.1"}, events)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Meta.Events != 1 || len(snap.Events) != 1 || snap.Events[0].SQL != "SELECT * FROM Orders" {
		t.Fatalf("快照回读异常: %+v", snap)
	}
	list := ListSnapshots(dir)
	if len(list) != 1 || list[0].Name != "worker" || list[0].Events != 1 {
		t.Fatalf("快照列表异常: %+v", list)
	}
	if err := DeleteSnapshot(path); err != nil {
		t.Fatal(err)
	}
	if len(ListSnapshots(dir)) != 0 {
		t.Fatal("删除快照后仍存在")
	}

	// CSV：UTF-8 BOM + 表头 + 数据行。
	var buf bytes.Buffer
	if err := WriteCSV(&buf, events); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if len(raw) < 3 || raw[0] != 0xEF || raw[1] != 0xBB || raw[2] != 0xBF {
		t.Fatal("CSV 缺少 UTF-8 BOM（Excel 会乱码）")
	}
	records, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("CSV 行数=%d want 2（表头+1）", len(records))
	}
	if records[0][0] != "时间" || records[1][3] != "250" {
		t.Fatalf("CSV 内容异常: %v", records)
	}
}

func TestSummarizeAndEventTime(t *testing.T) {
	if got := Summarize("SELECT\n  *\nFROM t", 0); got != "SELECT * FROM t" {
		t.Fatalf("摘要压平异常: %q", got)
	}
	if got := Summarize("abcdefghij", 4); got != "abcd…" {
		t.Fatalf("摘要截断异常: %q", got)
	}
	at := time.Date(2026, 12, 12, 2, 30, 1, 500000000, time.UTC)
	if got := EventTime(at); got != "02:30:01.500" {
		t.Fatalf("时间格式=%q", got)
	}
	if ModeLabel(EngineMSSQL, ModeXEvents) != "XEvents" || ModeLabel(EngineOracle, ModeSessionV) != "活跃会话" {
		t.Fatal("模式展示名异常")
	}
	if EngineMSSQL.Badge() != "MS" || EngineOracle.Badge() != "OR" {
		t.Fatal("引擎徽标异常")
	}
}

func TestCountSlowAndErrors(t *testing.T) {
	events := []TraceEvent{{DurationMS: 1200}, {DurationMS: 100}, {DurationMS: 600, Error: true}}
	if got := CountSlow(events, 500); got != 2 {
		t.Fatalf("慢查询计数=%d want 2", got)
	}
	if got := CountErrors(events); got != 1 {
		t.Fatalf("异常计数=%d want 1", got)
	}
}

func TestSnapshotDirMissingReturnsEmpty(t *testing.T) {
	if list := ListSnapshots(filepath.Join(t.TempDir(), "nope")); len(list) != 0 {
		t.Fatalf("不存在目录应返回空列表: %+v", list)
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("测试环境异常")
	}
}

func TestMSSQLXEventsIdlePollSkipsSystemHealth(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows map[string][][]string
	}{
		{"empty-ring-xml", map[string][][]string{"ring_buffer": {{`<RingBufferTarget eventCount="0"></RingBufferTarget>`}}}},
		{"empty-raw", map[string][][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeRunner{rows: tc.rows}
			e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{SessionName: "OpsTool_Trace_idle", AppName: "OpsTool"})
			e.mode, e.running = ModeXEvents, true
			events, err := e.pollXEvents(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(events) != 0 {
				t.Fatalf("idle poll returned %d events", len(events))
			}
			if len(r.queries) != 1 || !strings.Contains(r.queries[0], "ring_buffer") {
				t.Fatalf("idle poll queries=%v, want only our session ring_buffer", r.queries)
			}
			for _, q := range r.queries {
				if strings.Contains(strings.ToLower(q), "system_health") {
					t.Fatalf("idle XEvents poll queried system_health: %s", q)
				}
			}
		})
	}
	if !strings.Contains(BuildMSSQLDeadlockHealthQuery, ".nodes(") || !strings.Contains(BuildMSSQLDeadlockHealthQuery, "xml_deadlock_report") {
		t.Fatalf("health fallback query must filter deadlock nodes server-side: %s", BuildMSSQLDeadlockHealthQuery)
	}
}

func TestParseRingBufferStreamingNormalAndDeadlock(t *testing.T) {
	raw := "prefix-before-xml " + sampleRingXML
	events := ParseRingBuffer(raw, MSSQLConfig{AppName: "OpsTool"})
	if len(events) != 4 {
		t.Fatalf("streaming parse events=%d want 4", len(events))
	}
	if events[0].Kind != KindBatch || events[0].SQL != "SELECT * FROM Orders" {
		t.Fatalf("normal event lost: %+v", events[0])
	}
	if events[1].Kind != KindRPC || events[1].SQL != "exec proc_x @P1 = '9'" {
		t.Fatalf("rpc event lost: %+v", events[1])
	}
	if events[3].Kind != KindDeadlock || events[3].Deadlock == nil || events[3].Deadlock.Victim.SPID != 54 {
		t.Fatalf("deadlock event lost: %+v", events[3])
	}
}

func TestListSnapshotsHeaderPreservesMetadata(t *testing.T) {
	dir := t.TempDir()
	savedAt := time.Date(2026, 12, 12, 3, 4, 5, 0, time.UTC)
	events := make([]TraceEvent, 3)
	for i := range events {
		events[i] = TraceEvent{ID: itoa(int64(i)), Engine: EngineOracle, Kind: KindSQL, SQL: strings.Repeat("SELECT * FROM dual;", 64)}
	}
	path, err := SaveSnapshot(dir, SnapshotMeta{
		Name: "orders", Engine: EngineOracle, Mode: ModeSQLV, Host: "10.0.0.9:1521",
		Database: "ORCL", Filter: FilterSpec{MinDurationMS: 500, SlowOnly: true},
	}, events)
	if err != nil {
		t.Fatal(err)
	}
	// Pin SavedAt so the header metadata is deterministic across timezones.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var full Snapshot
	if err := json.Unmarshal(raw, &full); err != nil {
		t.Fatal(err)
	}
	full.Meta.SavedAt = savedAt
	if err := os.WriteFile(path, mustJSON(t, full), 0o644); err != nil {
		t.Fatal(err)
	}
	list := ListSnapshots(dir)
	if len(list) != 1 {
		t.Fatalf("snapshot list=%+v", list)
	}
	got := list[0]
	if got.Err != "" || got.Name != "orders" || got.Engine != EngineOracle || got.Mode != ModeSQLV ||
		got.Host != "10.0.0.9:1521" || got.Database != "ORCL" || got.Events != 3 || !got.SavedAt.Equal(savedAt) {
		t.Fatalf("snapshot header metadata lost: %+v", got)
	}
	// Corrupt and newer-version files stay reported as list errors.
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "future.json"), []byte(`{"version":99,"meta":{"name":"future"},"events":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	list = ListSnapshots(dir)
	seenFuture, seenBad := false, false
	for _, item := range list {
		if strings.HasSuffix(item.Path, "future.json") && strings.Contains(item.Err, "版本") {
			seenFuture = true
		}
		if strings.HasSuffix(item.Path, "bad.json") && item.Err != "" {
			seenBad = true
		}
	}
	if !seenFuture || !seenBad {
		t.Fatalf("header error cases missing: %+v", list)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
