package tnsnet

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/ocihook"
)

const encryptedNoticeText = "检测到加密连接，网络层无法解析明文 SQL，请改用本机 OCI 模式"
const eventQueueSize = 2048

// Config includes both the sniffer (ServerPort/Addresses) and proxy
// (ListenPort/TargetHost/TargetPort/Service) options. Unused fields are
// ignored by each engine.
type Config struct {
	Mode       tracer.Mode // optional; informational when using the unified constructor
	ServerPort int
	Addresses  []string
	ListenPort int
	TargetHost string
	TargetPort int
	Service    string
}

// SnifferConfig / ProxyConfig are aliases for callers that prefer mode-specific
// names; both engines consume the same Config.
type SnifferConfig = Config
type ProxyConfig = Config

// A late callback may only write to the recording that created it.
type recording struct {
	events    chan tracer.TraceEvent
	paused    atomic.Bool
	encrypted atomic.Bool
	captured  atomic.Int64
	dropped   atomic.Int64
}

func newRecording() *recording {
	return &recording{events: make(chan tracer.TraceEvent, eventQueueSize)}
}
func (e *recording) markEncrypted() { e.encrypted.Store(true) }
func (e *recording) enqueue(ev tracer.TraceEvent) {
	if e.paused.Load() {
		return
	}
	select {
	case e.events <- ev:
		e.captured.Add(1)
	default:
		e.dropped.Add(1)
	}
}

// SnifferEngine is the tracerSessionEngine implementation for raw-socket
// packet capture (Windows only, requires administrator privileges).
type SnifferEngine struct {
	cfg Config
	mu  sync.Mutex
	raw *sniffer
	run atomic.Pointer[recording]
}

func NewSnifferEngine(cfg Config) *SnifferEngine {
	if cfg.ServerPort <= 0 {
		cfg.ServerPort = 1521
	}
	e := &SnifferEngine{cfg: cfg}
	e.run.Store(newRecording())
	return e
}

func (e *SnifferEngine) Start(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.raw != nil {
		return nil
	}
	run := newRecording()
	raw, err := startSniffer(e.cfg, run.enqueue, run.markEncrypted)
	if err != nil {
		return err
	}
	e.raw = raw
	e.run.Store(run)
	return nil
}

func (e *SnifferEngine) Stop(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	raw := e.raw
	e.raw = nil
	if raw != nil {
		raw.stop()
	}
	return nil
}

func (e *SnifferEngine) current() *recording { return e.run.Load() }

func (e *SnifferEngine) Poll(ctx context.Context) ([]tracer.TraceEvent, error) {
	return drainNonBlocking(e.current().events), nil
}

func (e *SnifferEngine) Mode() tracer.Mode { return tracer.ModeOracleSniff }

func (e *SnifferEngine) Notice() string {
	e.mu.Lock()
	raw, run := e.raw, e.current()
	e.mu.Unlock()
	if raw != nil && run.encrypted.Load() {
		return encryptedNoticeText
	}
	if raw == nil {
		return "网络嗅探未启动"
	}
	st := raw.snapshot()
	return fmt.Sprintf("网络嗅探 · 网卡 %d · 端口 %d · 命中分段 %d · 捕获 SQL %d",
		st.sockets, st.serverPort, st.portSegments, run.captured.Load())
}

func (e *SnifferEngine) Pause()  { e.current().paused.Store(true) }
func (e *SnifferEngine) Resume() { e.current().paused.Store(false) }

// ProxyEngine is the tracerSessionEngine implementation for the local
// 127.0.0.1 TNS forwarding proxy (works as a normal user).
type ProxyEngine struct {
	cfg   Config
	mu    sync.Mutex
	proxy *proxy
	run   atomic.Pointer[recording]
}

func NewProxyEngine(cfg Config) *ProxyEngine {
	if cfg.TargetPort <= 0 {
		cfg.TargetPort = 1521
	}
	e := &ProxyEngine{cfg: cfg}
	e.run.Store(newRecording())
	return e
}

func (e *ProxyEngine) Start(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.proxy != nil {
		return nil
	}
	run := newRecording()
	p, err := startProxy(e.cfg, run.enqueue, run.markEncrypted)
	if err != nil {
		return err
	}
	e.proxy = p
	e.run.Store(run)
	return nil
}

func (e *ProxyEngine) Stop(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.proxy
	e.proxy = nil
	if p != nil {
		p.stop()
	}
	return nil
}

func (e *ProxyEngine) current() *recording { return e.run.Load() }

func (e *ProxyEngine) Poll(ctx context.Context) ([]tracer.TraceEvent, error) {
	return drainNonBlocking(e.current().events), nil
}

func (e *ProxyEngine) Mode() tracer.Mode { return tracer.ModeOracleProxy }

func (e *ProxyEngine) Notice() string {
	e.mu.Lock()
	p, run := e.proxy, e.current()
	e.mu.Unlock()
	if p != nil && run.encrypted.Load() {
		return encryptedNoticeText
	}
	if p == nil {
		return "TNS 代理未启动"
	}
	st := p.snapshot()
	msg := fmt.Sprintf("TNS 代理 监听 %s → %s:%d · 活跃 %d / 累计 %d · 捕获 SQL %d",
		st.listen, st.targetHost, st.targetPort, st.active, st.accepted, run.captured.Load())
	if st.lastError != "" {
		msg += " · " + st.lastError
	}
	return msg
}

// ListenAddr is the actual bound address (useful when ListenPort was 0).
func (e *ProxyEngine) ListenAddr() string {
	e.mu.Lock()
	p := e.proxy
	e.mu.Unlock()
	if p == nil {
		return ""
	}
	return p.listenAddr
}

// ConnStats returns the live active connection count and the cumulative
// accepted count. Consumers use it for the proxy onboarding card.
func (e *ProxyEngine) ConnStats() (active int, accepted int64) {
	e.mu.Lock()
	p := e.proxy
	e.mu.Unlock()
	if p == nil {
		return 0, 0
	}
	st := p.snapshot()
	return int(st.active), st.accepted
}

func (e *ProxyEngine) Pause()  { e.current().paused.Store(true) }
func (e *ProxyEngine) Resume() { e.current().paused.Store(false) }

func drainNonBlocking(ch <-chan tracer.TraceEvent) []tracer.TraceEvent {
	var out []tracer.TraceEvent
	for len(out) < 512 {
		select {
		case ev := <-ch:
			out = append(out, ev)
		default:
			return out
		}
	}
	return out
}

// buildNetworkEvent converts one parsed SQL into the OpsTool TraceEvent
// contract. It reuses the OCI hook's 32 KiB truncation and sensitive SQL
// omission policy and never writes raw traffic to disk.
func buildNetworkEvent(mode tracer.Mode, sql string, params []tracer.Param, durationMS float64, now time.Time,
	clientHost string, pid uint32, appName, service, route string) tracer.TraceEvent {
	if now.IsZero() {
		now = time.Now()
	}
	if len(sql) > ocihook.SQLLimit {
		sql = "[SQL 超过 32 KiB，已省略]"
	} else if ocihook.LocalSensitive.MatchString(sql) {
		sql = "[可能包含凭据，已省略 SQL]"
	}
	kind := tracer.KindSQL
	upper := strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";")))
	switch upper {
	case "COMMIT":
		kind = tracer.EventKind("COMMIT")
	case "ROLLBACK":
		kind = tracer.EventKind("ROLLBACK")
	}
	sample := "网络嗅探"
	if mode == tracer.ModeOracleProxy {
		sample = "TNS 代理"
	}
	raw := map[string]string{"route": route}
	if service != "" {
		raw["service"] = service
	}
	ev := tracer.TraceEvent{
		Engine: tracer.EngineOracle, Kind: kind, At: now, DurationMS: durationMS,
		Executions: 1, OracleSample: sample, SQL: sql, Params: params,
		ClientHost: clientHost, ClientIP: clientHost, ClientPID: int(pid),
		AppName: appName, Database: service, Raw: raw,
	}
	if durationMS >= 500 {
		ev.Slow = true
	}
	ev.Fingerprint = tracer.Fingerprint(ev)
	return ev
}
