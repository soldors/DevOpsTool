package tracer

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// CSVHeader 返回导出表头（两引擎共用一套列，缺列留空）。
func CSVHeader() []string {
	return []string{
		"时间", "引擎", "类型", "耗时(ms)", "CPU(ms)",
		"逻辑读/缓冲读", "物理读/磁盘读", "写入", "影响行数",
		"数据库", "Schema", "SPID/SID", "客户端主机", "应用/Module", "登录名",
		"SQL_ID", "等待类型", "异常", "采样口径", "实例", "执行次数", "平均耗时(ms)", "阻塞链", "SQL",
	}
}

// WriteCSV 以 UTF-8 BOM + CRLF 写出事件列表，避免 Excel 打开中文乱码。
func WriteCSV(w io.Writer, events []TraceEvent) error {
	return WriteCSVWithOptions(w, events, ExportOptions{})
}

// ExportOptions 控制导出时是否对 SQL 字面量/绑定参数做脱敏。
type ExportOptions struct {
	RedactSQL bool
}

// sanitizeCSVCell 防止电子表格公式注入：文本首字节为 = + - @ Tab CR 时前置单引号。
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// RedactEventsForExport 返回不修改原切片/映射的脱敏副本：SQL 归一化、清空参数与消息。
func RedactEventsForExport(events []TraceEvent) []TraceEvent {
	out := make([]TraceEvent, len(events))
	for i, ev := range events {
		red := ev
		red.SQL = Normalize(ev.SQL)
		red.Params = nil
		red.Fingerprint = ""
		red.Deadlock = nil // contains original victim and partner queries
		if ev.Raw != nil {
			// Raw adapter fields can include XML reports and full SQL. Only keep structural values.
			m := map[string]string{}
			for _, k := range []string{"error_number", "severity", "event_sequence", "CON_ID", "message", "sql_text", "batch_text", "statement"} {
				if v, ok := ev.Raw[k]; ok {
					m[k] = v
				}
			}
			if _, ok := m["message"]; ok {
				// 保留错误码等结构字段，但不再外泄可能回显的明文消息。
				m["message"] = ""
			}
			for _, k := range []string{"sql_text", "batch_text", "statement"} {
				if _, ok := m[k]; ok {
					m[k] = red.SQL
				}
			}
			red.Raw = m
		}
		out[i] = red
	}
	return out
}

// WriteCSVWithOptions 与 WriteCSV 相同，但可按 opts 对 SQL/参数脱敏后再写出。
func WriteCSVWithOptions(w io.Writer, events []TraceEvent, opts ExportOptions) error {
	if w == nil {
		return fmt.Errorf("tracer: nil writer")
	}
	if opts.RedactSQL {
		events = RedactEventsForExport(events)
	}
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	header := CSVHeader()
	local := false
	for _, ev := range events {
		if ev.ClientPID > 0 {
			local = true
			header = append(header, "客户端 PID", "执行结果", "错误代码")
			break
		}
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, ev := range events {
		row := csvRow(ev)
		if local {
			pid := ""
			if ev.ClientPID > 0 {
				pid = strconv.Itoa(ev.ClientPID)
			}
			row = append(row, pid, sanitizeCSVCell(ev.Raw["result"]), sanitizeCSVCell(ev.Raw["message"]))
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func csvRow(ev TraceEvent) []string {
	session := sanitizeCSVCell(ev.SessionID)
	if session == "" && ev.SPID != 0 {
		session = strconv.FormatInt(ev.SPID, 10)
	}
	app := ev.AppName
	if app == "" {
		app = ev.Module
	}
	logical := ev.LogicalReads
	if ev.Engine == EngineOracle {
		logical = ev.BufferGets
	}
	physical := ev.PhysicalReads
	if ev.Engine == EngineOracle {
		physical = ev.DiskReads
	}
	abnormal := ""
	if ev.Error {
		abnormal = "是"
	}
	inst, exec, avg := "", "", ""
	if ev.InstanceID > 0 {
		inst = itoa(ev.InstanceID)
	}
	if ev.Executions > 0 {
		exec = itoa(ev.Executions)
		avg = formatFloat(ev.ComparisonMS(), 3)
	}
	duration := formatFloat(ev.DurationMS, 3)
	if ev.OracleSample == OraclePreviousSample {
		duration = ""
	}
	return []string{
		ev.At.Format("2006-01-02 15:04:05.000"),
		sanitizeCSVCell(string(ev.Engine)),
		sanitizeCSVCell(string(ev.Kind)),
		duration,
		formatFloat(ev.CPUMS, 3),
		strconv.FormatInt(logical, 10),
		strconv.FormatInt(physical, 10),
		strconv.FormatInt(ev.Writes, 10),
		strconv.FormatInt(ev.RowCount, 10),
		sanitizeCSVCell(ev.Database),
		sanitizeCSVCell(ev.Schema),
		session,
		sanitizeCSVCell(ev.ClientHost),
		sanitizeCSVCell(app),
		sanitizeCSVCell(ev.Login),
		sanitizeCSVCell(ev.SQLID),
		sanitizeCSVCell(ev.WaitType),
		abnormal, sanitizeCSVCell(ev.OracleSample), inst, exec, avg, sanitizeCSVCell(ev.Blocker), sanitizeCSVCell(ev.SQL),
	}
}

func formatFloat(v float64, prec int) string {
	// 去掉多余的尾随 0，保持表格清爽（123.4 而不是 123.400）。
	s := strconv.FormatFloat(v, 'f', prec, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	return s
}

// EventTime 统一事件时间格式（UI 与 CSV 共用）。
func EventTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("15:04:05.000")
}
