package tracer

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// ParseOracleTrace reads dedicated-session SQL Trace (10046) text in file order.
// Only top-level calls are exposed. PARSE, WAIT, STAT and BINDS dumps are never SQL.
func ParseOracleTrace(r io.Reader) ([]TraceEvent, error) {
	const maxSize = 64 << 20
	lr := &io.LimitedReader{R: r, N: maxSize + 1}
	scanner := bufio.NewScanner(lr)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	type cursor struct {
		sql, id   string
		index     int
		recursive bool
	}
	cursors := map[string]*cursor{}
	var events []TraceEvent
	var at time.Time
	var sid, serial string
	var parsing *cursor
	var sql strings.Builder
	var retained int
	var baseTick int64
	var baseAt time.Time
	var line int
	for scanner.Scan() {
		line++
		raw := strings.TrimPrefix(scanner.Text(), "\uFEFF")
		text := strings.TrimSpace(raw)
		if parsing != nil {
			if text == "END OF STMT" {
				parsing.sql = sql.String()
				sql.Reset()
				parsing = nil
				continue
			}
			if sql.Len()+len(raw) > 1<<20 {
				return nil, fmt.Errorf("第 %d 行 SQL 超过 1 MiB", line)
			}
			if sql.Len() > 0 {
				sql.WriteByte('\n')
			}
			sql.WriteString(raw)
			continue
		}
		if strings.HasPrefix(text, "*** SESSION ID:(") {
			pair, _, _ := strings.Cut(strings.TrimPrefix(text, "*** SESSION ID:("), ")")
			sid, serial, _ = strings.Cut(pair, ".")
			clear(cursors)
		}
		if strings.HasPrefix(text, "*** ") && len(text) >= 27 {
			if stamp, err := time.ParseInLocation("2006-01-02 15:04:05.000", strings.Replace(text[4:27], "T", " ", 1), time.Local); err == nil {
				at = stamp
				baseTick = 0
			}
		}
		op, after, ok := strings.Cut(text, " #")
		if !ok {
			continue
		}
		end := strings.IndexAny(after, ": ")
		if end < 1 {
			continue
		}
		key := after[:end]
		if _, err := strconv.ParseUint(key, 10, 64); err != nil {
			continue
		}
		data := after[end+1:]
		fields := strings.FieldsFunc(data, func(c rune) bool { return c == ' ' || c == ',' })
		field := func(name string) string {
			for _, f := range fields {
				if v, ok := strings.CutPrefix(f, name+"="); ok {
					return strings.Trim(v, "'")
				}
			}
			return ""
		}
		number := func(name string) int64 { v, _ := strconv.ParseInt(field(name), 10, 64); return max(0, v) }
		c := cursors[key]
		switch op {
		case "PARSING IN CURSOR":
			if len(cursors) >= 65536 {
				return nil, fmt.Errorf("跟踪游标过多")
			}
			parsing = &cursor{id: field("sqlid"), recursive: number("dep") != 0, index: -1}
			cursors[key] = parsing
		case "WAIT":
			if c != nil && c.index >= 0 && !c.recursive {
				_, name, ok := strings.Cut(data, "nam='")
				if ok {
					name, _, _ = strings.Cut(name, "'")
					events[c.index].WaitType = name
				}
			}
		case "CLOSE":
			delete(cursors, key)
		case "EXEC", "FETCH", "ERROR", "PARSE ERROR":
			if number("dep") != 0 || c != nil && c.recursive {
				continue
			}
			if c == nil {
				if op != "EXEC" && op != "PARSE ERROR" {
					continue
				}
				c = &cursor{index: -1}
				cursors[key] = c
			}
			if op == "EXEC" && field("e") == "" {
				continue
			}
			if op == "EXEC" || op == "PARSE ERROR" {
				retained += len(c.sql)
				if retained > maxSize {
					return nil, fmt.Errorf("展开后的 SQL 超过 64 MiB，请分段导入")
				}
				if len(events) >= DefaultRingCapacity {
					return nil, fmt.Errorf("超过 %d 条执行记录，请分段导入", DefaultRingCapacity)
				}
				tick := number("tim")
				when := at
				if tick > 0 && !at.IsZero() {
					if baseTick == 0 {
						baseTick, baseAt = tick, at
					}
					if tick >= baseTick && tick-baseTick < 86400000000 {
						when = baseAt.Add(time.Duration(tick-baseTick) * time.Microsecond)
					}
				}
				c.index = len(events)
				ev := TraceEvent{Engine: EngineOracle, Kind: KindSQL, OracleSample: "SQL Trace", Executions: 1, ID: "trc:" + itoa(int64(line)), SessionID: sid, SPID: parseI(sid), SQLID: c.id, SQL: c.sql, At: when, Raw: map[string]string{"SERIAL#": serial, "cursor": key, "tim": field("tim")}}
				if op == "PARSE ERROR" {
					ev.Executions = 0
				}
				events = append(events, ev)
			}
			if c.index < 0 {
				continue
			}
			ev := &events[c.index]
			if op == "ERROR" || op == "PARSE ERROR" {
				ev.Error = true
				ev.Kind = KindError
				ev.Raw["message"] = fmt.Sprintf("ORA-%05d", number("err"))
				continue
			}
			ev.DurationMS += float64(number("e")) / 1000
			ev.AvgDurationMS = ev.DurationMS
			ev.CPUMS += float64(number("c")) / 1000
			ev.BufferGets += number("cr") + number("cu")
			ev.LogicalReads = ev.BufferGets
			ev.DiskReads += number("p")
			ev.PhysicalReads = ev.DiskReads
			ev.RowCount += number("r")
			ev.Slow = ev.DurationMS >= 500
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if lr.N <= 0 {
		return nil, fmt.Errorf("跟踪文件超过 64 MiB，请分段导入")
	}
	if len(events) == 0 {
		return nil, fmt.Errorf("未找到顶层 SQL Trace 执行记录")
	}
	return events, nil
}
