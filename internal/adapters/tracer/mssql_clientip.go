package tracer

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

const mssqlClientIPProbeRetryInterval = 5 * time.Minute

// normalizeMSSQLClientIP 只接受真实 IP 字面量；主机名、<local machine> 等一律丢弃。
func normalizeMSSQLClientIP(raw string) string {
	v := cleanField(raw)
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") && len(v) > 2 {
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	ip := net.ParseIP(v)
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// parseXEventClientIP 优先解析 XE 事件里已有的客户端 IP 字段（data/action 均可）。
func parseXEventClientIP(fields map[string]string) string {
	for _, key := range []string{
		"client_net_address", "client_ip_address", "client_ip", "client_address", "clientip",
	} {
		if v, ok := fields[key]; ok {
			if ip := normalizeMSSQLClientIP(v); ip != "" {
				return ip
			}
		}
		for k, v := range fields {
			if strings.EqualFold(k, key) {
				if ip := normalizeMSSQLClientIP(v); ip != "" {
					return ip
				}
			}
		}
	}
	return ""
}

// buildMSSQLDMVQuery 构造活跃会话查询。
// withClientIP=true 时在同一查询里按 session_id 关联 sys.dm_exec_connections；
// false 时退回旧版列结构，兼容缺少 client_net_address 列或权限不足的环境。
func buildMSSQLDMVQuery(cfg MSSQLConfig, withClientIP bool) string {
	cfg = cfg.withDefaults()
	app := strings.ReplaceAll(cfg.AppName, "'", "''")
	clientIPCol := ""
	clientIPJoin := ""
	if withClientIP {
		clientIPCol = ",\n       c.client_net_address"
		clientIPJoin = "\nLEFT JOIN sys.dm_exec_connections AS c ON c.session_id = r.session_id AND c.connection_id = r.connection_id"
	}
	return `SELECT r.session_id, r.start_time, r.status, r.command, r.cpu_time,
       r.total_elapsed_time, r.logical_reads, r.reads, r.writes, r.row_count,
       r.wait_type, r.blocking_session_id,
       DB_NAME(r.database_id) AS database_name,
       s.host_name, s.program_name, s.login_name,
       SUBSTRING(t.text, (r.statement_start_offset / 2) + 1,
                 ((CASE r.statement_end_offset WHEN -1 THEN DATALENGTH(t.text)
                        ELSE r.statement_end_offset END - r.statement_start_offset) / 2) + 1) AS statement_text,
       t.text AS batch_text` + clientIPCol + `
FROM sys.dm_exec_requests AS r
JOIN sys.dm_exec_sessions AS s ON s.session_id = r.session_id` + clientIPJoin + `
CROSS APPLY sys.dm_exec_sql_text(r.sql_handle) AS t
WHERE r.session_id <> @@SPID
  AND r.session_id <> ISNULL(r.blocking_session_id, 0) + 0 * 0
  AND s.is_user_process = 1
  AND ISNULL(s.program_name, N'') <> N'` + app + `'
ORDER BY r.total_elapsed_time DESC`
}

func (e *MSSQLEngine) pollMSSQLDMV(ctx context.Context) ([]TraceEvent, error) {
	withClientIP := e.mssqlDMVClientIPAllowed()
	events, err := e.queryMSSQLDMV(ctx, withClientIP)
	if err == nil {
		return events, nil
	}
	if !withClientIP {
		return nil, err
	}
	if isMSSQLClientIPUnsupportedError(err) {
		e.disableMSSQLDMVClientIP()
	}
	// 不走联表查询失败时立即退回原查询，保证原采集不中断。
	events, legacyErr := e.queryMSSQLDMV(ctx, false)
	if legacyErr != nil {
		return nil, legacyErr
	}
	return events, nil
}

func (e *MSSQLEngine) mssqlDMVClientIPAllowed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.dmvClientIPDisabledUntil.IsZero() || !time.Now().Before(e.dmvClientIPDisabledUntil)
}

func (e *MSSQLEngine) disableMSSQLDMVClientIP() {
	e.mu.Lock()
	e.dmvClientIPDisabledUntil = time.Now().Add(mssqlClientIPProbeRetryInterval)
	e.mu.Unlock()
}

func (e *MSSQLEngine) queryMSSQLDMV(ctx context.Context, withClientIP bool) ([]TraceEvent, error) {
	var out []TraceEvent
	now := time.Now()
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, buildMSSQLDMVQuery(e.cfg, withClientIP),
		func(cols []string, row []string) error {
			if len(row) < 18 {
				return nil
			}
			spid := parseI(row[0])
			ev := TraceEvent{
				Engine:        EngineMSSQL,
				Kind:          KindSQL,
				At:            parseMSSQLTime(row[1], now),
				DurationMS:    float64(parseI(row[5])), // total_elapsed_time 已是毫秒
				CPUMS:         float64(parseI(row[4])),
				LogicalReads:  parseI(row[6]),
				PhysicalReads: parseI(row[7]),
				Writes:        parseI(row[8]),
				RowCount:      parseI(row[9]),
				WaitType:      cleanField(row[10]),
				SPID:          spid,
				SessionID:     strconv.FormatInt(spid, 10),
				Database:      cleanField(row[12]),
				ClientHost:    cleanField(row[13]),
				ClientIP:      dmvRowClientIP(cols, row),
				AppName:       cleanField(row[14]),
				Login:         cleanField(row[15]),
				SQL:           strings.TrimSpace(row[16]),
			}
			if blocker := parseI(row[11]); blocker > 0 {
				ev.Blocker = "SPID " + strconv.FormatInt(blocker, 10)
				ev.Kind = KindLock
			}
			ev.Slow = ev.DurationMS >= e.cfg.SlowMS
			ev.Fingerprint = Fingerprint(ev)
			out = append(out, ev)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func dmvRowClientIP(cols, row []string) string {
	if idx := findColumnIndex(cols, "client_net_address"); idx >= 0 && idx < len(row) {
		return normalizeMSSQLClientIP(row[idx])
	}
	if len(row) > 18 {
		return normalizeMSSQLClientIP(row[18])
	}
	return ""
}

func findColumnIndex(cols []string, name string) int {
	for i, c := range cols {
		if strings.EqualFold(strings.TrimSpace(c), name) {
			return i
		}
	}
	return -1
}

// ---------- XEvents 缺 IP 时的一次批补全 ----------

type mssqlClientIPSession struct {
	spid        int64
	clientIP    string
	login       string
	app         string
	host        string
	loginTime   time.Time
	loginTimeOK bool
}

// buildMSSQLClientIPQuery 用一次批查询取回同一批事件涉及的会话 IP 与登录时间。
func buildMSSQLClientIPQuery(spids []int64) string {
	if len(spids) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`SELECT c.session_id, c.client_net_address,
       ISNULL(s.login_name, N'') AS login_name,
       ISNULL(s.program_name, N'') AS program_name,
       ISNULL(s.host_name, N'') AS host_name,
       CONVERT(varchar(33), DATEADD(minute, DATEDIFF(minute, GETDATE(), GETUTCDATE()), s.login_time), 126) + 'Z' AS login_time_utc
FROM sys.dm_exec_connections AS c
JOIN sys.dm_exec_sessions AS s ON s.session_id = c.session_id
WHERE c.session_id IN (`)
	for i, spid := range spids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(spid, 10))
	}
	b.WriteByte(')')
	return b.String()
}

func (e *MSSQLEngine) mssqlClientIPEnrichAllowed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !time.Now().Before(e.clientIPEnrichDisabledUntil)
}

func (e *MSSQLEngine) disableMSSQLClientIPEnrich() {
	e.mu.Lock()
	e.clientIPEnrichDisabledUntil = time.Now().Add(mssqlClientIPProbeRetryInterval)
	e.mu.Unlock()
}

// enrichMSSQLClientIPs 仅对仍缺 IP 的事件做一次批量 DMV 补全。
// 补全失败静默忽略，绝不影响原 XEvents 采集结果。
func (e *MSSQLEngine) enrichMSSQLClientIPs(ctx context.Context, events []TraceEvent) {
	if len(events) == 0 {
		return
	}
	seen := make(map[int64]struct{}, len(events))
	spids := make([]int64, 0, len(events))
	for _, ev := range events {
		if ev.ClientIP != "" || ev.SPID <= 0 {
			continue
		}
		if _, ok := seen[ev.SPID]; ok {
			continue
		}
		seen[ev.SPID] = struct{}{}
		spids = append(spids, ev.SPID)
	}
	if len(spids) == 0 || !e.mssqlClientIPEnrichAllowed() {
		return
	}
	sort.Slice(spids, func(i, j int) bool { return spids[i] < spids[j] })
	query := buildMSSQLClientIPQuery(spids)
	if query == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	sessions := make(map[int64]mssqlClientIPSession, len(spids))
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, query,
		func(cols []string, row []string) error {
			ses, ok := parseMSSQLClientIPSession(cols, row)
			if ok {
				if prior, exists := sessions[ses.spid]; exists && prior.clientIP != ses.clientIP {
					ses.clientIP = ""
				}
				sessions[ses.spid] = ses
			}
			return nil
		})
	if err != nil {
		if isMSSQLClientIPUnsupportedError(err) {
			e.disableMSSQLClientIPEnrich()
		}
		return
	}
	for i := range events {
		ev := &events[i]
		if ev.ClientIP != "" || ev.SPID <= 0 {
			continue
		}
		ses, ok := sessions[ev.SPID]
		if !ok || ses.clientIP == "" || !ses.loginTimeOK {
			continue
		}
		// SPID 复用防护：事件时间早于当前占用该 SPID 的会话登录时间，绝不回填。
		if ev.At.Before(ses.loginTime) {
			continue
		}
		if !mssqlClientIPIdentityMatches(*ev, ses) {
			continue
		}
		ev.ClientIP = ses.clientIP
	}
}

func parseMSSQLClientIPSession(cols, row []string) (mssqlClientIPSession, bool) {
	if len(row) < 6 {
		return mssqlClientIPSession{}, false
	}
	value := func(name string, fallback int) string {
		if idx := findColumnIndex(cols, name); idx >= 0 && idx < len(row) {
			return row[idx]
		}
		if fallback >= 0 && fallback < len(row) {
			return row[fallback]
		}
		return ""
	}
	spid := parseI(value("session_id", 0))
	if spid <= 0 {
		return mssqlClientIPSession{}, false
	}
	loginTime, ok := parseMSSQLClientIPTime(value("login_time_utc", 5))
	return mssqlClientIPSession{
		spid:        spid,
		clientIP:    normalizeMSSQLClientIP(value("client_net_address", 1)),
		login:       cleanField(value("login_name", 2)),
		app:         cleanField(value("program_name", 3)),
		host:        cleanField(value("host_name", 4)),
		loginTime:   loginTime,
		loginTimeOK: ok,
	}, true
}

func parseMSSQLClientIPTime(raw string) (time.Time, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05.9999999",
		"2006-01-02 15:04:05.9999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// mssqlClientIPIdentityMatches 校验事件自带的登录名/应用名/主机名与当前会话一致。
// 事件未携带的身份字段视为未声明；只要携带了，就必须与 DMV 行一致。
func mssqlClientIPIdentityMatches(ev TraceEvent, ses mssqlClientIPSession) bool {
	check := func(evVal, sesVal string) bool {
		v := strings.TrimSpace(evVal)
		if v == "" {
			return true
		}
		s := strings.TrimSpace(sesVal)
		return s != "" && strings.EqualFold(v, s)
	}
	return check(ev.Login, ses.login) &&
		check(ev.AppName, ses.app) &&
		check(ev.ClientHost, ses.host)
}

// isMSSQLClientIPUnsupportedError 识别旧版列缺失、对象不存在、权限不足等结构性错误。
func isMSSQLClientIPUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"invalid column", "invalid object", "does not exist",
		"permission", "denied", "not have permission", "view server state",
		"sys.dm_exec_connections", "列名无效", "对象名无效", "权限",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	for _, code := range []string{"207", "208", "229", "230", "262", "297", "300"} {
		if strings.Contains(msg, "mssql: "+code+" ") || strings.Contains(msg, "error "+code+")") {
			return true
		}
	}
	return false
}
