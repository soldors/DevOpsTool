package tracer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

type clientIPTestRunner struct {
	queries []string
	handle  func(sql string, fn func(cols []string, row []string) error) (int, error)
}

func (r *clientIPTestRunner) StreamQuery(ctx context.Context, t core.Target, s core.Secrets, sql string,
	fn func(cols []string, row []string) error) (int, error) {
	r.queries = append(r.queries, sql)
	if r.handle != nil {
		return r.handle(sql, fn)
	}
	return 0, nil
}

func (r *clientIPTestRunner) Exec(ctx context.Context, t core.Target, s core.Secrets, sql string) error {
	return nil
}

func dmvTestRow(spid int64, start string, ip string) []string {
	return []string{
		itoa(spid), start, "running", "SELECT", "10", "120",
		"100", "5", "2", "3", "", "0",
		"Orders", "DEV-01", "WardApp.exe", "his_user",
		"SELECT * FROM Orders", "SELECT * FROM Orders", ip,
	}
}

func dmvTestCols() []string {
	return []string{
		"session_id", "start_time", "status", "command", "cpu_time",
		"total_elapsed_time", "logical_reads", "reads", "writes", "row_count",
		"wait_type", "blocking_session_id", "database_name", "host_name",
		"program_name", "login_name", "statement_text", "batch_text", "client_net_address",
	}
}

func TestMSSQLClientIPNormalizeAndDMVQuery(t *testing.T) {
	for raw, want := range map[string]string{
		"10.0.0.5":        "10.0.0.5",
		" 10.0.0.5 \x00":  "10.0.0.5",
		"::ffff:10.0.0.5": "10.0.0.5",
		"<local machine>": "",
		"DEV-01":          "",
		"":                "",
	} {
		if got := normalizeMSSQLClientIP(raw); got != want {
			t.Fatalf("normalizeMSSQLClientIP(%q)=%q want %q", raw, got, want)
		}
	}

	cfg := MSSQLConfig{AppName: "OpsTool"}
	withIP := BuildMSSQLDMVQuery(cfg)
	for _, want := range []string{
		"sys.dm_exec_requests", "sys.dm_exec_connections", "c.client_net_address",
		"LEFT JOIN sys.dm_exec_connections AS c ON c.session_id = r.session_id",
	} {
		if !strings.Contains(withIP, want) {
			t.Fatalf("DMV 查询缺少 %q\n%s", want, withIP)
		}
	}
	legacy := buildMSSQLDMVQuery(cfg, false)
	if strings.Contains(legacy, "client_net_address") || strings.Contains(legacy, "dm_exec_connections") {
		t.Fatalf("旧版回退查询不应包含连接 DMV: %s", legacy)
	}
	if !strings.Contains(legacy, "sys.dm_exec_requests") || !strings.Contains(legacy, "program_name") {
		t.Fatalf("旧版回退查询不完整: %s", legacy)
	}
}

func TestParseXEventClientIPFieldPriority(t *testing.T) {
	xml := `<RingBufferTarget>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:00Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_hostname"><value>10.9.9.9</value></action>
    <action name="client_net_address"><value>10.1.2.3</value></action>
    <action name="client_ip"><value>10.1.2.4</value></action>
    <action name="session_id"><value>57</value></action>
    <action name="sql_text"><value>SELECT 1</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:01Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_hostname"><value>10.9.9.9</value></action>
    <action name="client_net_address"><value>&lt;local machine&gt;</value></action>
    <action name="session_id"><value>58</value></action>
    <action name="sql_text"><value>SELECT 2</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:02Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_hostname"><value>10.9.9.9</value></action>
    <action name="session_id"><value>59</value></action>
    <action name="sql_text"><value>SELECT 3</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:03Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_net_address"><value>&lt;local machine&gt;</value></action>
    <action name="client_ip"><value>10.1.2.5</value></action>
    <action name="session_id"><value>60</value></action>
    <action name="sql_text"><value>SELECT 4</value></action>
  </event>
</RingBufferTarget>`
	events := ParseRingBuffer(xml, MSSQLConfig{AppName: "OpsTool"})
	if len(events) != 4 {
		t.Fatalf("解析事件数=%d want 4", len(events))
	}
	if events[0].ClientIP != "10.1.2.3" {
		t.Fatalf("应优先取 client_net_address，实得 %q", events[0].ClientIP)
	}
	if events[1].ClientIP != "" {
		t.Fatalf("<local machine> 不应作为 IP: %q", events[1].ClientIP)
	}
	if events[2].ClientIP != "" {
		t.Fatalf("主机名 10.9.9.9 不应被当成客户端 IP: %q", events[2].ClientIP)
	}
	if events[3].ClientIP != "10.1.2.5" {
		t.Fatalf("主字段非法时应继续尝试其他客户端 IP 字段，实得 %q", events[3].ClientIP)
	}
}

func TestMSSQLDMVPollCollectsClientNetAddress(t *testing.T) {
	r := &clientIPTestRunner{}
	r.handle = func(sql string, fn func(cols []string, row []string) error) (int, error) {
		if !strings.Contains(sql, "client_net_address") {
			return 0, errors.New("应该走带 client_net_address 的 DMV 查询")
		}
		return 2, func() error {
			if err := fn(dmvTestCols(), dmvTestRow(11, "2026-12-12 02:30:00", "192.168.1.50")); err != nil {
				return err
			}
			return fn(nil, dmvTestRow(12, "2026-12-12 02:30:01", "<local machine>"))
		}()
	}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{AppName: "OpsTool"})
	e.mode = ModeDMV
	e.running = true
	events, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("DMV 事件数=%d want 2", len(events))
	}
	if events[0].ClientIP != "192.168.1.50" || events[0].SPID != 11 {
		t.Fatalf("DMV 客户端 IP 映射异常: %+v", events[0])
	}
	if events[1].ClientIP != "" {
		t.Fatalf("<local machine> 不应作为 IP: %+v", events[1])
	}
	if len(r.queries) != 1 {
		t.Fatalf("DMV 采集应仅执行 1 条查询，实得 %d", len(r.queries))
	}
}

func TestMSSQLDMVFallbackKeepsCollectionWhenClientIPUnsupported(t *testing.T) {
	r := &clientIPTestRunner{}
	r.handle = func(sql string, fn func(cols []string, row []string) error) (int, error) {
		if strings.Contains(sql, "client_net_address") {
			return 0, errors.New("mssql: 207: Invalid column name 'client_net_address'.")
		}
		if !strings.Contains(sql, "sys.dm_exec_requests") {
			return 0, nil
		}
		row := dmvTestRow(21, "2026-12-12 02:30:00", "")[:18]
		if err := fn(nil, row); err != nil {
			return 0, err
		}
		return 1, nil
	}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{AppName: "OpsTool"})
	e.mode = ModeDMV
	e.running = true
	for i := 0; i < 2; i++ {
		events, err := e.Poll(context.Background())
		if err != nil {
			t.Fatalf("第 %d 次 Poll 不应失败: %v", i+1, err)
		}
		if i == 0 && (len(events) != 1 || events[0].SQL != "SELECT * FROM Orders") {
			t.Fatalf("旧版回退未保留采集结果: %+v", events)
		}
	}
	withIPCount, legacyCount := 0, 0
	for _, q := range r.queries {
		if strings.Contains(q, "client_net_address") {
			withIPCount++
		} else if strings.Contains(q, "sys.dm_exec_requests") {
			legacyCount++
		}
	}
	if withIPCount != 1 {
		t.Fatalf("不支持时应只探测一次带 IP 的查询，实得 %d 次", withIPCount)
	}
	if legacyCount != 2 {
		t.Fatalf("两次 Poll 都应执行旧版查询，实得 %d 次", legacyCount)
	}
}

func TestMSSQLXEventsClientIPBatchEnrichAndSPIDReuseGuard(t *testing.T) {
	xml := `<RingBufferTarget>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:00Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="client_hostname"><value>DEV-01</value></action>
    <action name="session_id"><value>57</value></action>
    <action name="username"><value>his_user</value></action>
    <action name="sql_text"><value>SELECT 57</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:01Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="client_hostname"><value>DEV-01</value></action>
    <action name="session_id"><value>58</value></action>
    <action name="username"><value>his_user</value></action>
    <action name="sql_text"><value>SELECT 58</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:02Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="client_hostname"><value>DEV-01</value></action>
    <action name="session_id"><value>59</value></action>
    <action name="username"><value>his_user</value></action>
    <action name="sql_text"><value>SELECT 59</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:03Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="client_hostname"><value>DEV-01</value></action>
    <action name="session_id"><value>60</value></action>
    <action name="username"><value>his_user</value></action>
    <action name="sql_text"><value>SELECT 60</value></action>
  </event>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:04Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_net_address"><value>10.8.8.8</value></action>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="session_id"><value>61</value></action>
    <action name="sql_text"><value>SELECT 61</value></action>
  </event>
</RingBufferTarget>`
	r := &clientIPTestRunner{}
	connectionsQueries := 0
	r.handle = func(sql string, fn func(cols []string, row []string) error) (int, error) {
		if strings.Contains(sql, "ring_buffer") {
			return 1, fn(nil, []string{xml})
		}
		if strings.Contains(sql, "sys.dm_exec_connections") {
			connectionsQueries++
			rows := [][]string{
				{"57", "10.1.2.3", "his_user", "WardApp.exe", "DEV-01", "2026-12-12T01:00:00Z"},
				{"58", "10.1.2.9", "his_user", "WardApp.exe", "DEV-01", "2026-12-12T03:00:00Z"}, // 登录晚于事件：SPID 复用
				{"59", "10.1.2.7", "his_user", "WardApp.exe", "OTHER-HOST", "2026-12-12T01:00:00Z"},
				{"60", "<local machine>", "his_user", "WardApp.exe", "DEV-01", "2026-12-12T01:00:00Z"},
				{"61", "10.1.2.8", "his_user", "WardApp.exe", "DEV-01", "2026-12-12T01:00:00Z"},
				{"62", "10.1.2.6", "his_user", "WardApp.exe", "DEV-01", "not-a-time"},
			}
			for _, row := range rows {
				if err := fn(nil, row); err != nil {
					return 0, err
				}
			}
			return len(rows), nil
		}
		return 0, nil
	}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{AppName: "OpsTool", Interval: time.Millisecond})
	e.running = true
	events, err := e.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 {
		t.Fatalf("事件数=%d want 5", len(events))
	}
	bySPID := make(map[int64]TraceEvent, len(events))
	for _, ev := range events {
		bySPID[ev.SPID] = ev
	}
	if bySPID[57].ClientIP != "10.1.2.3" {
		t.Fatalf("关联会话应补全 IP，实得 %q", bySPID[57].ClientIP)
	}
	if bySPID[58].ClientIP != "" {
		t.Fatalf("SPID 复用的旧事件不应回填 IP: %q", bySPID[58].ClientIP)
	}
	if bySPID[59].ClientIP != "" {
		t.Fatalf("会话身份不匹配不应回填 IP: %q", bySPID[59].ClientIP)
	}
	if bySPID[60].ClientIP != "" {
		t.Fatalf("非法 client_net_address 不应回填: %q", bySPID[60].ClientIP)
	}
	if bySPID[61].ClientIP != "10.8.8.8" {
		t.Fatalf("XE 已有 IP 应优先保留: %q", bySPID[61].ClientIP)
	}
	if connectionsQueries != 1 {
		t.Fatalf("同一批事件应只查一次 DMV，实得 %d 次", connectionsQueries)
	}
	foundBatch := false
	for _, q := range r.queries {
		if strings.Contains(q, "sys.dm_exec_connections") {
			if strings.Contains(q, "IN (57,58,59,60)") && !strings.Contains(q, "61") {
				foundBatch = true
			}
		}
	}
	if !foundBatch {
		t.Fatalf("批查询未按缺失 IP 的 SPID 一次查回: %v", r.queries)
	}
}

func TestMSSQLXEventsClientIPEnrichPermissionFailureDoesNotBreak(t *testing.T) {
	xml := `<RingBufferTarget>
  <event name="sql_batch_completed" timestamp="2026-12-12T02:30:00Z">
    <data name="duration"><value>1000</value></data>
    <action name="client_app_name"><value>WardApp.exe</value></action>
    <action name="session_id"><value>57</value></action>
    <action name="username"><value>his_user</value></action>
    <action name="sql_text"><value>SELECT 1</value></action>
  </event>
</RingBufferTarget>`
	r := &clientIPTestRunner{}
	r.handle = func(sql string, fn func(cols []string, row []string) error) (int, error) {
		if strings.Contains(sql, "ring_buffer") {
			return 1, fn(nil, []string{xml})
		}
		if strings.Contains(sql, "sys.dm_exec_connections") {
			return 0, errors.New("mssql: 229: The SELECT permission was denied on the object 'dm_exec_connections'.")
		}
		return 0, nil
	}
	e := NewMSSQLEngine(r, core.Target{}, core.Secrets{}, MSSQLConfig{AppName: "OpsTool", Interval: time.Millisecond})
	e.running = true
	events, err := e.Poll(context.Background())
	if err != nil {
		t.Fatalf("IP 补全权限不足不应破坏 XEvents 采集: %v", err)
	}
	if len(events) != 1 || events[0].ClientIP != "" {
		t.Fatalf("权限不足时应保留事件且 IP 为空: %+v", events)
	}
	// 权限错误进入冷却，即使清掉节流时间也不应再次高频查询。
	e.mu.Lock()
	e.mu.Unlock()
	e.enrichMSSQLClientIPs(context.Background(), []TraceEvent{{SPID: 57, At: time.Now()}})
	connectionQueries := 0
	for _, q := range r.queries {
		if strings.Contains(q, "sys.dm_exec_connections") {
			connectionQueries++
		}
	}
	if connectionQueries != 1 {
		t.Fatalf("权限不足后不应反复查询，实得 %d 次", connectionQueries)
	}
}
