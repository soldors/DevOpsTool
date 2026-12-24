package main

import (
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"

	"opstool/internal/adapters/tracer"
)

// Cached on explicit filter changes / start, never enumerate interfaces during paint.
type oracleMachine struct {
	host string
	ips  []string
}

func currentOracleMachine() oracleMachine {
	name, _ := os.Hostname()
	return oracleMachine{host: name, ips: traceLocalIPs()}
}

func oracleMachineName(v string) string {
	v = strings.TrimSuffix(strings.TrimSpace(v), ".")
	if i := strings.LastIndexByte(v, '\\'); i >= 0 {
		v = v[i+1:]
	}
	return v
}

func (m oracleMachine) isHost(value string) bool {
	value = oracleMachineName(value)
	if value == "" || m.host == "" {
		return false
	}
	if _, err := netip.ParseAddr(value); err == nil {
		return false
	}
	short, _, _ := strings.Cut(value, ".")
	local := oracleMachineName(m.host)
	localShort, _, _ := strings.Cut(local, ".")
	return strings.EqualFold(value, local) || (short == value || local == localShort) && strings.EqualFold(short, localShort)
}

func (m oracleMachine) isIP(value string) bool {
	ip, err := netip.ParseAddr(strings.TrimSpace(value))
	return err == nil && slices.Contains(m.ips, ip.Unmap().String())
}

func (m oracleMachine) matches(ev tracer.TraceEvent) bool {
	if ev.ClientIP != "" {
		return m.isIP(ev.ClientIP)
	}
	return m.isHost(ev.ClientHost) || m.isIP(ev.ClientHost)
}

// V$SESSION.MACHINE normally holds a name, not a peer IP. A local IP
// can select this machine, but never manufacture a peer address for export.
func (m oracleMachine) viewMatches(f tracer.FilterSpec, ev tracer.TraceEvent) bool {
	return m.matchesCompiled(compileTracerFilter(f), ev)
}
func (m oracleMachine) matchesCompiled(f compiledTracerFilter, ev tracer.TraceEvent) bool {
	if ev.Engine != tracer.EngineOracle || (f.ClientIP == "" && f.ClientHost == "") {
		return f.matches(ev)
	}
	if f.ClientIP != "" && ev.ClientIP == "" && m.isIP(f.ClientIP) && m.isHost(ev.ClientHost) {
		f.ClientIP = ""
	}
	if f.ClientHost != "" && strings.EqualFold(f.ClientHost, m.host) {
		if !m.matches(ev) {
			return false
		}
		f.ClientHost = ""
	}
	return f.matches(ev)
}

func (d *nativeWindow) openOracleMachine() {
	if d.app.settings.LocalOracle.Disabled {
		return
	}
	st := &d.app.tracer
	from := st.activeSession()
	if from == nil || from.engine != tracer.EngineOracle || from.assetID == "" || from.status == tracerReplay {
		return
	}
	m := currentOracleMachine()
	if m.host == "" && len(m.ips) == 0 {
		d.setToast("无法识别本机，请检查主机名或网卡")
		return
	}
	f := st.filter
	f.ClientHost, f.ClientIP = "", ""
	var s *tracerSession
	for i, c := range st.sessions {
		if c.assetID == from.assetID && c.machine != nil && c.client.pid == 0 {
			d.tracerActivateSession(i)
			s = c
			break
		}
	}
	if s == nil {
		s = d.tracerOpenTab(from.assetID, f, false)
		if s == nil {
			return
		}
		s.connName += " · 本机"
		s.mode = tracer.ModeSessionV
	}
	s.machine = &m
	st.machine = m
	st.filter = f
	st.advancedOpen = false
	st.follow = true
	st.detailTab = 0
	st.view.hbar.Pos = 0
	d.tracerFilterChanged()
	if s.status == tracerPaused {
		d.tracerResume(s)
	} else {
		d.tracerStart(s)
	}
}

func (s *tracerSession) appendScopedTraceBatch(events []tracer.TraceEvent, policy localOraclePolicy) {
	if !policy.permitsSession(s) {
		return
	}
	// OCI Hook events come from the exact target process already pinned by the
	// pipe/session; they have no V$SESSION PROCESS column and must not be
	// filtered by the database-sampling scope logic.
	if s.mode == tracer.ModeLocalOCI {
		s.ring.Append(events...)
		return
	}
	if isTracerNetMode(s.mode) {
		for _, ev := range events {
			name := oracleProgramName(ev.AppName)
			if name == "" {
				// 未识别出 .exe 名：仅监控模式跳过，排除模式/全部模式保留。
				if policy.Mode == "include" {
					continue
				}
			} else if !policy.allows(name) {
				continue
			}
			s.ring.Append(ev)
		}
		return
	}
	if s.machine == nil {
		s.ring.Append(events...)
		return
	}
	// Scope before storage so snapshots and counts also exclude remote sessions.
	clientPID := strconv.FormatUint(uint64(s.client.pid), 10)
	for _, ev := range events {
		if s.client.pid != 0 {
			pid, _, _ := strings.Cut(strings.TrimSpace(ev.Raw["PROCESS"]), ":")
			if pid != clientPID {
				continue
			}
			ev.ClientPID = int(s.client.pid)
		}
		if s.machine.matches(ev) && (s.client.pid != 0 || policy.allows(ev.AppName)) {
			s.ring.Append(ev)
		}
	}
}
