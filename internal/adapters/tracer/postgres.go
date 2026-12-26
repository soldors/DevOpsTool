package tracer

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// PostgresActivityQuery 是严格只读的 pg_stat_activity 查询；排除自身连接与 idle。
const PostgresActivityQuery = `SELECT pid, usename, COALESCE(host(client_addr), client_hostname, ''), datname, application_name, state, wait_event_type, wait_event, EXTRACT(EPOCH FROM (clock_timestamp()-query_start))*1000, array_to_string(pg_blocking_pids(pid), ','), query FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND state IS NOT NULL AND state <> 'idle' AND query IS NOT NULL`

type PostgresConfig struct {
	Interval time.Duration
	Filter   FilterSpec
	AppName  string
}

func (c PostgresConfig) withDefaults() PostgresConfig {
	if c.Interval < 300*time.Millisecond {
		c.Interval = time.Second
	}
	if c.AppName == "" {
		c.AppName = "OpsTool"
	}
	return c
}

type PostgresEngine struct {
	runner  QueryRunner
	target  core.Target
	secrets core.Secrets
	cfg     PostgresConfig

	mu      sync.Mutex
	running bool
	notice  string
	lastErr error
	seen    map[string]struct{}
	seenQ   []string
}

func NewPostgresEngine(runner QueryRunner, target core.Target, secrets core.Secrets, cfg PostgresConfig) *PostgresEngine {
	return &PostgresEngine{runner: runner, target: target, secrets: secrets, cfg: cfg.withDefaults(), seen: map[string]struct{}{}}
}

func NewPostgreSQLEngine(runner QueryRunner, target core.Target, secrets core.Secrets, cfg PostgresConfig) *PostgresEngine {
	return NewPostgresEngine(runner, target, secrets, cfg)
}

func PostgresTraceEngine(runner QueryRunner, target core.Target, secrets core.Secrets, cfg PostgresConfig) *PostgresEngine {
	return NewPostgresEngine(runner, target, secrets, cfg)
}

func (e *PostgresEngine) Start(context.Context) error {
	if e == nil || e.runner == nil {
		return errors.New("PostgreSQL 只读追踪引擎未就绪")
	}
	e.mu.Lock()
	e.running, e.notice, e.lastErr = true, "", nil
	e.mu.Unlock()
	return nil
}

func (e *PostgresEngine) Stop(context.Context) error {
	if e != nil {
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
	}
	return nil
}

func (e *PostgresEngine) Mode() Mode { return ModePGActivity }

func (e *PostgresEngine) Notice() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.notice
}

func postgresPermissionHint(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "permission denied") || strings.Contains(msg, "pg_read_all_stats") || strings.Contains(msg, "must be superuser") || strings.Contains(msg, "insufficient privilege") {
		return "PostgreSQL 追踪需要读取 pg_stat_activity 的权限：请授予 pg_read_all_stats 或使用超级用户后重试"
	}
	return ""
}

func (e *PostgresEngine) Poll(ctx context.Context) ([]TraceEvent, error) {
	e.mu.Lock()
	running := e.running
	e.mu.Unlock()
	if !running {
		return nil, nil
	}
	var out []TraceEvent
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, PostgresActivityQuery, func(cols []string, row []string) error {
		q := strings.TrimSpace(multiDBField(cols, row, 10, "query"))
		if q == "" {
			return nil
		}
		pidText := strings.TrimSpace(multiDBField(cols, row, 0, "pid"))
		durText := strings.TrimSpace(multiDBField(cols, row, 8, "EXTRACT"))
		key := pidText + "|" + q + "|" + durText
		e.mu.Lock()
		_, dup := e.seen[key]
		if !dup {
			e.seen[key] = struct{}{}
			e.seenQ = append(e.seenQ, key)
			if len(e.seenQ) > 40000 {
				for _, old := range e.seenQ[:20000] {
					delete(e.seen, old)
				}
				copy(e.seenQ, e.seenQ[20000:])
				clear(e.seenQ[len(e.seenQ)-20000:])
				e.seenQ = e.seenQ[:len(e.seenQ)-20000]
			}
		}
		e.mu.Unlock()
		if dup {
			return nil
		}
		pid, _ := strconv.ParseInt(pidText, 10, 64)
		waitType := strings.TrimSpace(multiDBField(cols, row, 7, "wait_event"))
		if waitType == "" {
			waitType = strings.TrimSpace(multiDBField(cols, row, 6, "wait_event_type"))
		}
		ev := TraceEvent{
			Engine: EnginePostgres, Kind: KindSQL, At: time.Now(),
			DurationMS: parseF(durText),
			SPID:       pid, SessionID: pidText,
			Database:   strings.TrimSpace(multiDBField(cols, row, 3, "datname")),
			ClientHost: strings.TrimSpace(multiDBField(cols, row, 2, "host")),
			AppName:    strings.TrimSpace(multiDBField(cols, row, 4, "application_name")),
			Login:      strings.TrimSpace(multiDBField(cols, row, 1, "usename")),
			WaitType:   waitType,
			Blocker:    strings.TrimSpace(multiDBField(cols, row, 9, "pg_blocking_pids")),
			SQL:        q,
			Raw: map[string]string{
				"state":           strings.TrimSpace(multiDBField(cols, row, 5, "state")),
				"wait_event_type": strings.TrimSpace(multiDBField(cols, row, 6, "wait_event_type")),
				"wait_event":      strings.TrimSpace(multiDBField(cols, row, 7, "wait_event")),
			},
		}
		ev.Fingerprint = Fingerprint(ev)
		out = append(out, ev)
		return nil
	})
	if err != nil {
		if hint := postgresPermissionHint(err); hint != "" {
			e.mu.Lock()
			e.notice, e.lastErr = hint, err
			e.mu.Unlock()
			return nil, errors.New(hint)
		}
		e.mu.Lock()
		e.lastErr = err
		e.mu.Unlock()
		return nil, err
	}
	return out, nil
}
