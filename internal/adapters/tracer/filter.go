package tracer

import (
	"net/netip"
	"strconv"
	"strings"
)

// Match 判断事件是否命中前端快筛条件（毫秒级，不中断采集）。
//
// 服务端下推条件由引擎在 SQL 里完成，这里只处理 Keyword / ExcludeSystem /
// SlowOnly / ErrorOnly / 以及阈值兜底，保证即使引擎未下推也能正确筛选。
func (f FilterSpec) Match(ev TraceEvent) bool {
	if f.ProceduresOnly && !IsProcedureEvent(ev) {
		return false
	}
	if f.LocksOnly && ev.Kind != KindLock && ev.Kind != KindDeadlock && ev.Blocker == "" && !strings.HasPrefix(strings.ToLower(ev.WaitType), "enq:") {
		return false
	}
	if f.ClientIP != "" {
		ip := ev.ClientIP
		if ip == "" {
			ip = ev.ClientHost
		}
		got, ge := netip.ParseAddr(strings.TrimSpace(ip))
		want, we := netip.ParseAddr(strings.TrimSpace(f.ClientIP))
		if ge != nil || we != nil || got.Unmap() != want.Unmap() {
			return false
		}
	}
	if f.SlowOnly && !isSlowSample(ev, f.SlowThreshold()) {
		return false
	}
	if f.ErrorOnly && !ev.Error && ev.Kind != KindError {
		return false
	}
	if f.MinDurationMS > 0 && ev.ComparisonMS() < f.MinDurationMS {
		return false
	}
	if f.ExcludeSystem && isSystemNoise(ev) {
		return false
	}
	if f.HideNoise && isTransactionProbeNoise(ev) {
		return false
	}
	if f.SQLID != "" && !strings.EqualFold(ev.SQLID, f.SQLID) {
		return false
	}
	if f.Fingerprint != "" && Fingerprint(ev) != f.Fingerprint {
		return false
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" && !matchKeyword(ev, kw) {
		return false
	}
	return true
}

// isTransactionProbeNoise 命中高频事务边界与框架探测噪音：
// COMMIT / ROLLBACK / SELECT SYSDATE FROM DUAL / DBMS_TRANSACTION / SELECT 1 FROM DUAL。
func isTransactionProbeNoise(ev TraceEvent) bool {
	kind := strings.ToUpper(strings.TrimSpace(string(ev.Kind)))
	if kind == "COMMIT" || kind == "ROLLBACK" {
		return true
	}
	sql := strings.Join(strings.Fields(strings.ToUpper(strings.TrimSpace(ev.SQL))), " ")
	sql = strings.TrimSpace(strings.TrimSuffix(sql, ";"))
	if sql == "COMMIT" || sql == "COMMIT WORK" || sql == "ROLLBACK" || sql == "ROLLBACK WORK" {
		return true
	}
	if strings.Contains(sql, "SP_RESET_CONNECTION") {
		return true
	}
	if strings.HasPrefix(sql, "SET TRANSACTION ISOLATION LEVEL ") && !strings.Contains(sql, ";") {
		return true
	}
	return strings.Contains(sql, "DBMS_TRANSACTION") ||
		strings.Contains(sql, "SELECT SYSDATE FROM DUAL") ||
		strings.Contains(sql, "SELECT 1 FROM DUAL")
}

// matchKeyword 在 SQL/库/Schema/会话/应用/主机/登录名里做大小写不敏感子串匹配。
func matchKeyword(ev TraceEvent, kw string) bool {
	needle := strings.ToLower(kw)
	for _, field := range [...]string{
		ev.SQL, ev.Database, ev.Schema, ev.SessionID, ev.AppName, ev.Module,
		ev.Raw["XID"], ev.Raw["PROGRAM_NAME"], ev.Raw["CURRENT_NAME"], ev.Raw["ENTRY_NAME"], ev.Raw["CLIENT_IDENTIFIER"], ev.ClientHost, ev.ClientIP, ev.Login, ev.SQLID, ev.WaitType, ev.Blocker,
		strconv.FormatInt(ev.SPID, 10),
	} {
		if field != "" && containsFoldASCII(field, needle) {
			return true
		}
	}
	return false
}

// containsFoldASCII 对纯 ASCII 文本做零分配的大小写无关子串匹配；
// 含非 ASCII UTF-8 时安全回退 strings.ToLower。lowerNeedle 应为小写关键字。
func containsFoldASCII(haystack, lowerNeedle string) bool {
	if lowerNeedle == "" {
		return true
	}
	ascii := true
	for i := 0; i < len(haystack); i++ {
		if haystack[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		for i := 0; i < len(lowerNeedle); i++ {
			if lowerNeedle[i] >= 0x80 {
				ascii = false
				break
			}
		}
	}
	if !ascii {
		return strings.Contains(strings.ToLower(haystack), strings.ToLower(lowerNeedle))
	}
	n := len(lowerNeedle)
	if n > len(haystack) {
		return false
	}
	for i := 0; i+n <= len(haystack); i++ {
		ok := true
		for j := 0; j < n; j++ {
			a, b := haystack[i+j], lowerNeedle[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// ContainsFoldASCII 导出给 UI 层复用同一条零分配快筛热路径。
func ContainsFoldASCII(haystack, lowerNeedle string) bool {
	return containsFoldASCII(haystack, lowerNeedle)
}

// isSystemNoise 识别系统噪音（系统库 / 系统应用名 / 内部会话）。
func isSystemNoise(ev TraceEvent) bool {
	db := strings.ToLower(ev.Database)
	switch db {
	case "master", "msdb", "model", "tempdb":
		return true
	}
	if strings.HasPrefix(db, "sys.") {
		return true
	}
	app := strings.ToLower(ev.AppName)
	if strings.Contains(app, "opstool") || strings.Contains(app, "dbopsstudio") {
		return true
	}
	if strings.EqualFold(ev.Schema, "sys") {
		return true
	}
	mod := strings.ToLower(ev.Module)
	if mod == "dbms_scheduler" || mod == "dbms_job" {
		return true
	}
	return false
}

// FilterEvents 对事件列表应用快筛，返回新切片（保持原顺序）。
func FilterEvents(events []TraceEvent, f FilterSpec) []TraceEvent {
	out := make([]TraceEvent, 0, len(events))
	for _, ev := range events {
		if f.Match(ev) {
			out = append(out, ev)
		}
	}
	return out
}

// CountSlow 统计慢查询条数。
func CountSlow(events []TraceEvent, thresholdMS float64) int {
	if thresholdMS <= 0 {
		thresholdMS = 500
	}
	n := 0
	for _, ev := range events {
		if isSlowSample(ev, thresholdMS) {
			n++
		}
	}
	return n
}

// CountErrors 统计异常条数。
func CountErrors(events []TraceEvent) int {
	n := 0
	for _, ev := range events {
		if ev.Error || ev.Kind == KindError {
			n++
		}
	}
	return n
}

func isSlowSample(ev TraceEvent, threshold float64) bool {
	if ev.Engine == EngineOracle {
		return ev.ComparisonMS() >= threshold
	}
	return ev.Slow || ev.DurationMS >= threshold
}
