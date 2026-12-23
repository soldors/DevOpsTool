package tnsnet

import (
	"bytes"
	"net"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"opstool/internal/adapters/tracer"
)

const (
	tnsTypeConnect  = 0x01
	tnsTypeRefuse   = 0x04
	tnsTypeRedirect = 0x05
	tnsTypeData     = 0x06
	tnsHeaderLen    = 8
	maxSQLText      = 64 * 1024
	dedupeWindow    = 300 * time.Millisecond
	minSQLLen       = 6
)

var (
	tnsPrintableRun = regexp.MustCompile(`[\x09\x0A\x0D\x20-\x7E]{6,}`)
	tnsSQLKeyword   = regexp.MustCompile(`(?i)\b(SELECT|INSERT|UPDATE|DELETE|MERGE|WITH|CREATE|ALTER|DROP|TRUNCATE|BEGIN|DECLARE|COMMIT|ROLLBACK|GRANT|REVOKE|ANALYZE|CALL|LOCK)\b`)
)

// LocalIPv4Addresses 枚举本机全部非回环 IPv4 地址（用于嗅探网卡选择）。
func LocalIPv4Addresses() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() || ipNet.IP.To4() == nil {
			continue
		}
		out = append(out, ipNet.IP.String())
	}
	return out
}

// parser is the TNS framer/SQL extractor for one client connection. Every
// mutable field is guarded by mu: the proxy feeds it from the client pump and
// calls response from the server pump concurrently.
type parser struct {
	mu            sync.Mutex
	buf           []byte
	service       string
	target        string
	serviceAtomic atomic.Value
	targetAtomic  atomic.Value
	lastSeen      time.Time
	lastSQL       string
	lastEmit      time.Time
	emit          func(sql string, params []tracer.Param, durationMS float64, now time.Time)
	emitFn        func(sql string, params []tracer.Param, durationMS float64, now time.Time)
	packets       int64
	encrypted     bool
	onEncrypt     func()

	pendingBindSQL string
	pendingBindAt  time.Time
	pendingBindBuf []byte
	pendingSQL     string
	pendingParams  []tracer.Param
	pendingAt      time.Time

	// Per-flow sniffer process attribution cache (guarded independently because
	// emitSQL is called while p.mu is held).
	attrMu       sync.Mutex
	attrPID      uint32
	attrApp      string
	attrResolved bool
	attrMisses   int
	attrLastTry  time.Time
}

// tnsParser is kept as the descriptive alias used by the original reference
// implementation and its tests.
type tnsParser = parser

func newParser(emit func(sql string, params []tracer.Param, durationMS float64, now time.Time)) *parser {
	return &parser{emit: emit, lastSeen: time.Now()}
}

func (p *parser) setTarget(target string) {
	p.mu.Lock()
	p.target = target
	p.mu.Unlock()
	p.targetAtomic.Store(target)
}

func (p *parser) targetOf() string {
	if v := p.targetAtomic.Load(); v != nil {
		return v.(string)
	}
	return ""
}

func (p *parser) serviceOf() string {
	if v := p.serviceAtomic.Load(); v != nil {
		return v.(string)
	}
	return ""
}

func (p *parser) lastActivity() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastSeen
}

// feed consumes client→server TNS bytes. It never calls response: RTT is
// measured only when bytes return in the server→client direction.
func (p *parser) feed(data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.lastSeen = now
	buf := append(p.buf, data...)
	start := buf[:0]
	rest := buf
	for len(rest) >= tnsHeaderLen {
		length := int(rest[0])<<8 | int(rest[1])
		if length < tnsHeaderLen || length > 2*1024*1024 {
			rest = rest[1:]
			continue
		}
		if len(rest) < length {
			break
		}
		packet := rest[:length]
		rest = rest[length:]
		p.handlePacketLocked(packet, now)
		if len(rest) > 2*1024*1024 {
			// Drop the unparsable tail so memory stays bounded.
			rest = rest[:0]
			break
		}
	}
	remaining := len(rest)
	consumed := len(buf) - remaining
	switch {
	case remaining == 0:
		if cap(start) > 256*1024 {
			p.buf = nil
		} else {
			// Rewind to the start of the allocation so subsequent appends reuse it.
			p.buf = start[:0]
		}
	case consumed > 4096 || consumed > remaining:
		// Move the partial packet to the front instead of drifting right forever.
		copy(buf, rest)
		p.buf = buf[:remaining]
	default:
		p.buf = rest
	}
}

func (p *parser) handlePacketLocked(packet []byte, now time.Time) {
	if len(packet) < tnsHeaderLen {
		return
	}
	p.packets++
	switch packet[4] {
	case tnsTypeConnect:
		text := asciiOf(packet)
		if idx := strings.Index(strings.ToUpper(text), "SERVICE_NAME="); idx >= 0 {
			rest := text[idx+len("SERVICE_NAME="):]
			if end := strings.IndexByte(rest, ')'); end > 0 {
				p.service = rest[:end]
				p.serviceAtomic.Store(p.service)
			}
		}
	case tnsTypeData:
		payload := packet[tnsHeaderLen:]
		if isEncryptedPayload(payload) {
			if !p.encrypted {
				p.encrypted = true
				if p.onEncrypt != nil {
					p.onEncrypt()
				}
			}
			return
		}
		if p.pendingBindSQL != "" {
			if now.Sub(p.pendingBindAt) <= 2*time.Second {
				p.pendingBindBuf = append(p.pendingBindBuf, payload...)
				params := extractTTCBindParameters(p.pendingBindSQL, p.pendingBindBuf)
				if !hasUnresolvedParam(params) {
					if p.pendingSQL == p.pendingBindSQL {
						p.pendingParams = params
					}
					p.pendingBindSQL = ""
					p.pendingBindBuf = p.pendingBindBuf[:0]
				}
			} else {
				p.pendingBindSQL = ""
				p.pendingBindBuf = p.pendingBindBuf[:0]
			}
		}
		p.extractSQLLocked(payload, now)
	}
}

func isEncryptedPayload(payload []byte) bool {
	marker := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	// TCPS starts the encrypted record at the beginning of the DATA payload
	// (occasionally after the two-byte data flags). Scan only the prefix:
	// finding this magic must not turn normal SQL containing marker-like
	// bytes in the middle into an encrypted stream.
	limit := len(payload)
	if limit > 64 {
		limit = 64
	}
	return bytes.Contains(payload[:limit], marker)
}

// detectRedirect recognizes a server→client REDIRECT packet and updates the
// parser's target after the complete listener reply is available.
func (p *parser) detectRedirect(data []byte) string {
	addr := parseRedirect(data)
	if addr != "" {
		p.mu.Lock()
		p.target = addr
		p.mu.Unlock()
		p.targetAtomic.Store(addr)
	}
	return addr
}

func parseRedirect(data []byte) string {
	if len(data) < tnsHeaderLen || data[4] != tnsTypeRedirect {
		return ""
	}
	text := asciiOf(data)
	host, port := "", ""
	for _, pair := range strings.Split(text, ")") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		up := strings.ToUpper(pair)
		if !strings.HasPrefix(up, "(") {
			up = "(" + up
		}
		switch {
		case strings.HasPrefix(up, "(HOST="):
			host = strings.Trim(strings.TrimPrefix(up, "(HOST="), ` "'`)
			// Keep original case of host: re-read from pair after the prefix.
			if i := strings.IndexByte(pair, '='); i >= 0 {
				host = strings.Trim(pair[i+1:], ` "'`)
			}
		case strings.HasPrefix(up, "(PORT="):
			if i := strings.IndexByte(pair, '='); i >= 0 {
				port = strings.Trim(pair[i+1:], ` "'`)
			}
		}
	}
	if host == "" || port == "" {
		return ""
	}
	result := net.JoinHostPort(host, port)
	if _, _, err := net.SplitHostPort(result); err != nil {
		return ""
	}
	return result
}

func (p *parser) response(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastSeen = now
	p.flushPendingLocked(now)
}

func (p *parser) flushPendingLocked(now time.Time) {
	if p.pendingSQL == "" {
		return
	}
	duration := now.Sub(p.pendingAt).Seconds() * 1000
	if duration < 0 {
		duration = 0
	}
	sql, params := p.pendingSQL, p.pendingParams
	p.pendingSQL, p.pendingParams, p.pendingAt = "", nil, time.Time{}
	if p.emit != nil {
		p.emit(sql, params, duration, now)
	} else if p.emitFn != nil {
		p.emitFn(sql, params, duration, now)
	}
}

func hasUnresolvedParam(params []tracer.Param) bool {
	for _, prm := range params {
		if prm.Value == "<未解析>" {
			return true
		}
	}
	return false
}

func (p *parser) extractSQLLocked(payload []byte, now time.Time) {
	var sql string
	if sql = extractWithOpi(payload); sql == "" {
		if sql = readUTF16SQL(payload); sql == "" {
			if sql = readASCIIKeywordSQL(payload); sql == "" {
				sql = extractRunSQL(payload)
			}
		}
	}
	if sql == "" {
		return
	}
	params := extractTTCBindParameters(sql, payload)
	if len(scanBindOccurrences(sql)) > 0 && hasUnresolvedParam(params) && p.pendingBindSQL != sql {
		p.pendingBindSQL = sql
		p.pendingBindAt = now
		p.pendingBindBuf = append(p.pendingBindBuf[:0], payload...)
	}
	if sql == p.lastSQL && now.Sub(p.lastEmit) < dedupeWindow {
		return
	}
	p.lastSQL, p.lastEmit = sql, now
	// A new request may arrive before the previous response. Flush the older
	// statement at this moment instead of overwriting and losing it.
	if p.pendingSQL != "" {
		p.flushPendingLocked(now)
	}
	p.pendingSQL, p.pendingParams, p.pendingAt = sql, params, now
}

// sqlKeywords is the extraction keyword whitelist (SQLTracker compatible).
var sqlKeywords = []string{
	"SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "CREATE", "ALTER", "DROP",
	"TRUNCATE", "BEGIN", "DECLARE", "WITH", "CALL", "COMMIT", "ROLLBACK", "EXPLAIN",
}

// ttcOpiFuncs are OALL OPI function opcodes (0x47/0x4A/0x4C/0x4E/0x5E/0x66).
var ttcOpiFuncs = map[byte]bool{0x47: true, 0x4A: true, 0x4C: true, 0x4E: true, 0x5E: true, 0x66: true}

func extractWithOpi(payload []byte) string {
	for i := 0; i+2 < len(payload); i++ {
		if payload[i] != 0x03 || !ttcOpiFuncs[payload[i+1]] {
			continue
		}
		start := i + 2
		if sql := readUTF16SQL(payload[start:]); isPlausibleSQL(sql) {
			return sql
		}
		if sql := readASCIIKeywordSQL(payload[start:]); isPlausibleSQL(sql) {
			return sql
		}
	}
	return ""
}

func readUTF16SQL(payload []byte) string {
	for i := 0; i+8 < len(payload); i++ {
		if !looksLikeUTF16Keyword(payload, i) {
			continue
		}
		var b strings.Builder
		for j := i; j+1 < len(payload) && b.Len() <= maxSQLText; j += 2 {
			ch := uint16(payload[j]) | uint16(payload[j+1])<<8
			if ch == 0 {
				break
			}
			if ch < 0x20 && ch != '\r' && ch != '\n' && ch != '\t' {
				break
			}
			b.WriteRune(rune(ch))
		}
		sql := strings.TrimSpace(b.String())
		if isPlausibleSQL(sql) {
			return sql
		}
	}
	return ""
}

func readASCIIKeywordSQL(payload []byte) string {
	for i := 0; i+6 < len(payload); i++ {
		if !looksLikeASCIIKeyword(payload, i) {
			continue
		}
		var b strings.Builder
		for j := i; j < len(payload) && b.Len() <= maxSQLText; j++ {
			ch := payload[j]
			if ch == 0 {
				break
			}
			if ch < 0x20 && ch != '\t' && ch != '\n' && ch != '\r' {
				break
			}
			b.WriteByte(ch)
		}
		sql := decodeOracleText(strings.TrimSpace(b.String()))
		if isPlausibleSQL(sql) {
			return sql
		}
	}
	return ""
}

func extractRunSQL(payload []byte) string {
	for _, loc := range tnsPrintableRun.FindAllIndex(payload, -1) {
		seg := payload[loc[0]:loc[1]]
		if len(seg) < minSQLLen || !tnsSQLKeyword.Match(seg) {
			continue
		}
		sql := decodeOracleText(strings.TrimSpace(string(seg)))
		if len(sql) > maxSQLText {
			sql = sql[:maxSQLText]
		}
		if isPlausibleSQL(sql) {
			return sql
		}
	}
	return ""
}

func decodeOracleText(s string) string {
	if s == "" || strings.ToValidUTF8(s, "") == s {
		return s
	}
	decoded, _, err := transform.String(simplifiedchinese.GB18030.NewDecoder(), s)
	if err == nil {
		return strings.ReplaceAll(decoded, "\uFFFD", "")
	}
	return s
}

func looksLikeUTF16Keyword(payload []byte, at int) bool {
	for _, kw := range sqlKeywords {
		if at+len(kw)*2 > len(payload) {
			continue
		}
		ok := true
		for i := 0; i < len(kw); i++ {
			if payload[at+i*2] != kw[i] || payload[at+i*2+1] != 0 {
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

func looksLikeASCIIKeyword(payload []byte, at int) bool {
	for _, kw := range sqlKeywords {
		if at+len(kw) > len(payload) {
			continue
		}
		ok := true
		for i := 0; i < len(kw); i++ {
			c := payload[at+i]
			if c != kw[i] && c != kw[i]+32 {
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

func isPlausibleSQL(sql string) bool {
	if len(strings.TrimSpace(sql)) < minSQLLen {
		return false
	}
	upper := strings.ToUpper(strings.TrimSpace(sql))
	for _, kw := range sqlKeywords {
		if strings.HasPrefix(upper, kw) {
			return true
		}
	}
	return false
}

func asciiOf(data []byte) string {
	var b strings.Builder
	for _, c := range data {
		if c >= 0x20 && c < 0x7F {
			b.WriteByte(c)
		}
	}
	return b.String()
}
