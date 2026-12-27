package tracer

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func FuzzParseRingBuffer(f *testing.F) {
	f.Add(`<RingBufferTarget><event name="sql_batch_completed" timestamp="2026-12-27T01:00:00.000Z"><data name="batch_text"><value>SELECT * FROM Orders WHERE note = N'中文'</value></data><data name="duration"><value>15000</value></data></event></RingBufferTarget>`)
	f.Add(`<RingBufferTarget><event name="rpc_completed" timestamp="bad-time"><data name="statement"><value>EXEC sp_executesql N'SELECT 1'</value></data><data name="xml_deadlock_report"><value><deadlock><victim-list><victimProcess id="p1"/></victim-list><process-list><process id="p1" spid="10" inputbuf="SELECT 1"/></process-list><resource-list/></deadlock></value></data></event></RingBufferTarget>`)
	f.Add(`<RingBufferTarget><event name="attention">` + strings.Repeat("<a>", 3000) + "\x00\xff\xfe" + strings.Repeat("</a>", 100))
	f.Add("garbage prefix <RingBufferTarget><event name='x'\x00 broken='\\' ")
	f.Add(strings.Repeat("not xml \x00\xff", 4096))

	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 64<<20 { // Fuzz 输入自身限幅，避免测试进程被超大语料耗尽内存
			raw = raw[:64<<20]
		}
		evs := ParseRingBuffer(raw, MSSQLConfig{})
		if len(evs) > maxRingBufferEvents {
			t.Fatalf("event count exceeded cap: %d", len(evs))
		}
		for i := range evs {
			if evs[i].Engine != EngineMSSQL {
				t.Fatalf("unexpected engine %q", evs[i].Engine)
			}
		}
	})
}

func TestParseRingBufferMalformedBounds(t *testing.T) {
	// 死锁 owners×waiters 笛卡尔积放大：大量持有者与等待者交叉时边数严格受限且快速完成。
	var sb strings.Builder
	sb.WriteString(`<RingBufferTarget><event name="xml_deadlock_report" timestamp="2026-12-27T00:00:00Z"><data name="sql_text"><value>SELECT 1</value></data><data name="xml_deadlock_report"><value><deadlock><victim-list><victimProcess id="p0"/></victim-list><process-list>`)
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&sb, `<process id="p%d" spid="%d" inputbuf="SELECT 1"/>`, i, i+1)
	}
	sb.WriteString(`</process-list><resource-list><ridlock objectname="dbo.t"><owner-list>`)
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&sb, `<owner id="p%d"/>`, i)
	}
	sb.WriteString(`</owner-list><waiter-list>`)
	for i := 200; i < 600; i++ {
		fmt.Fprintf(&sb, `<waiter id="p%d"/>`, i)
	}
	sb.WriteString(`</waiter-list></ridlock></resource-list></deadlock></value></data></event></RingBufferTarget>`)

	done := make(chan int, 1)
	go func() {
		evs := ParseRingBuffer(sb.String(), MSSQLConfig{SlowMS: 100})
		n := -1
		if len(evs) > 0 && evs[0].Deadlock != nil {
			n = len(evs[0].Deadlock.Cycle)
		}
		done <- n
	}()
	select {
	case n := <-done:
		if n < 0 || n != maxDeadlockLinks {
			t.Fatalf("deadlock cycle links got=%d want capped %d (must parse valid deadlock XML)", n, maxDeadlockLinks)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ParseRingBuffer on high-fanout deadlock XML did not finish promptly")
	}

	// 单批海量微型事件被 maxRingBufferEvents 截断，不无限占用内存。
	var many strings.Builder
	many.WriteString("<RingBufferTarget>")
	for i := 0; i < maxRingBufferEvents+50; i++ {
		many.WriteString(`<event name="attention"/>`)
	}
	many.WriteString("</RingBufferTarget>")
	if got := len(ParseRingBuffer(many.String(), MSSQLConfig{})); got != maxRingBufferEvents {
		t.Fatalf("micro-event cap got=%d want=%d", got, maxRingBufferEvents)
	}
}

func FuzzParseMSSQLSpExecutesql(f *testing.F) {
	f.Add(`EXEC sys.sp_executesql N'SELECT * FROM Orders WHERE id=@p1 AND note=@p10', N'@p1 int, @p10 nvarchar(50)', @p1 = 42, @p10 = N'O''Brien'`)
	f.Add(`EXECUTE sp_executesql @stmt=N'SELECT @a, @b', @params=N'@a int, @b nvarchar(20)', @a=NULL, @b=N'多行'`)
	f.Add(`exec [sys].[sp_executesql] N'SELECT 1', N'', @extra=1;`)
	f.Add("EXEC sp_executesql N'SELECT \x00 -- ''unterminated, N'@p nvarchar(10)', @p=N'*/ DROP TABLE x --'")
	f.Add("exec\tsp_executesql\r\nN'(((((', N'@a decimal(18,4)', @a=-1.25e+3\xff\xfe")
	f.Add("EXEC sp_executesql N'SELECT 1', N'@p1 int', " + strings.Repeat("@p1=1,", 5000) + "1")

	f.Fuzz(func(t *testing.T, sql string) {
		if len(sql) > 32<<20 {
			sql = sql[:32<<20]
		}
		body, params, ok := ParseMSSQLSpExecutesql(sql)
		if !ok {
			return
		}
		if len(params) > maxSpExecuteParamList {
			t.Fatalf("parsed params exceed cap: %d", len(params))
		}
		for _, p := range params {
			if !strings.HasPrefix(p.Name, "@") || p.Name == "@" {
				t.Fatalf("invalid param name %q", p.Name)
			}
		}
		out := FormatMSSQLWithParams(body, params)
		if len(out) > maxFormattedSQLBytes+len(body) {
			t.Fatalf("FormatMSSQLWithParams output exceeded size budget: %d", len(out))
		}
		// 含 */ 的参数值经数值注释路径输出时不得逃逸注释边界。
		pv := "*/ DROP TABLE x --"
		m := mssqlFormatParam("@p", Param{Type: "int", Value: pv})
		if strings.Count(m, "*/") != 1 || !strings.HasSuffix(m, " */") {
			t.Fatalf("param comment breakout: %q", m)
		}
	})
}

func TestMSSQLSpExecutesqlMalformedBounds(t *testing.T) {
	if _, _, ok := ParseMSSQLSpExecutesql(strings.Repeat("a", maxSpExecuteSQLBytes+1)); ok {
		t.Fatal("oversized sp_executesql text was accepted")
	}
	args := make([]string, maxSpExecuteParamList+10)
	for i := range args {
		args[i] = "@p=1"
	}
	if _, _, ok := ParseMSSQLSpExecutesql("EXEC sp_executesql N'SELECT 1', N'@p int', " + strings.Join(args, ",")); ok {
		t.Fatal("oversized argument list was accepted")
	}
	// NUL 载荷与超长重复占位符展开（防 OOM）不 panic 且输出受预算约束。
	_, _, _ = ParseMSSQLSpExecutesql("EXEC\x00 sp_executesql\x00 N'\x00'")
	repeated := strings.Repeat("@p,", 200000)
	out := FormatMSSQLWithParams(repeated, []Param{{Name: "@p", Value: strings.Repeat("x", 512)}})
	if len(out) > maxFormattedSQLBytes+len(repeated) {
		t.Fatalf("repeated placeholder expansion exceeded budget: %d", len(out))
	}
	_ = FormatMSSQLWithParams("SELECT @p, 'unclosed, [unclosed, /* unclosed", []Param{{Name: "@p", Value: "1"}})
}
