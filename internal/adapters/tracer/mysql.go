package tracer

import (
	"context"
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// QueryRunner 是 MySQL/PostgreSQL 只读追踪所需的最小查询能力（适配器原生满足）。
type QueryRunner interface {
	StreamQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error)
}

// MySQLProcessListQuery 是严格只读的进程列表查询；排除自身连接与 Sleep。
const MySQLProcessListQuery = "SELECT ID, USER, HOST, DB, COMMAND, TIME, STATE, INFO FROM information_schema.PROCESSLIST WHERE ID <> CONNECTION_ID() AND COMMAND <> 'Sleep' AND INFO IS NOT NULL"

type MySQLConfig struct {
	Interval time.Duration
	Filter   FilterSpec
	AppName  string
}

func (c MySQLConfig) withDefaults() MySQLConfig {
	if c.Interval < 300*time.Millisecond {
		c.Interval = time.Second
	}
	if c.AppName == "" {
		c.AppName = "OpsTool"
	}
	return c
}

type MySQLEngine struct {
	runner  QueryRunner
	target  core.Target
	secrets core.Secrets
	cfg     MySQLConfig

	mu         sync.Mutex
	running    bool
	notice     string
	lastErr    error
	seen       map[[32]byte]struct{}
	seq        int64
	generation uint64
	polling    chan struct{}
}

func NewMySQLEngine(runner QueryRunner, target core.Target, secrets core.Secrets, cfg MySQLConfig) *MySQLEngine {
	return &MySQLEngine{runner: runner, target: target, secrets: secrets, cfg: cfg.withDefaults(), polling: make(chan struct{}, 1)}
}

func MySQLTraceEngine(runner QueryRunner, target core.Target, secrets core.Secrets, cfg MySQLConfig) *MySQLEngine {
	return NewMySQLEngine(runner, target, secrets, cfg)
}

func (e *MySQLEngine) Start(context.Context) error {
	if e == nil || e.runner == nil {
		return errors.New("MySQL 只读追踪引擎未就绪")
	}
	e.mu.Lock()
	e.running, e.notice, e.lastErr = true, "", nil
	e.seen = nil
	e.generation++
	e.mu.Unlock()
	return nil
}

func (e *MySQLEngine) Stop(context.Context) error {
	if e != nil {
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
	}
	return nil
}

func (e *MySQLEngine) Mode() Mode { return ModeProcessList }

func (e *MySQLEngine) Notice() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.notice
}

func multiDBField(cols, row []string, idx int, names ...string) string {
	for i, c := range cols {
		for _, n := range names {
			if strings.EqualFold(strings.TrimSpace(c), n) && i < len(row) {
				return row[i]
			}
		}
	}
	if idx >= 0 && idx < len(row) {
		return row[idx]
	}
	return ""
}

func mysqlPermissionHint(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "denied") || strings.Contains(msg, "permission") || strings.Contains(msg, "1227") || strings.Contains(msg, "1044") {
		return "MySQL 追踪需要 PROCESS 权限：请授予该账号 PROCESS 权限后重试（只读查询 information_schema.PROCESSLIST）"
	}
	return ""
}

func (e *MySQLEngine) Poll(ctx context.Context) ([]TraceEvent, error) {
	select {
	case e.polling <- struct{}{}:
		defer func() { <-e.polling }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	e.mu.Lock()
	running, gen, previous := e.running, e.generation, e.seen
	e.mu.Unlock()
	if !running {
		return nil, nil
	}
	// Compare only against the previous successful sample. Keep digests, not SQL.
	next := make(map[[32]byte]struct{})
	var out []TraceEvent
	_, err := e.runner.StreamQuery(ctx, e.target, e.secrets, MySQLProcessListQuery, func(cols []string, row []string) error {
		info := strings.TrimSpace(multiDBField(cols, row, 7, "INFO"))
		if info == "" {
			return nil
		}
		idText := strings.TrimSpace(multiDBField(cols, row, 0, "ID"))
		timeText := strings.TrimSpace(multiDBField(cols, row, 5, "TIME"))
		key := sha256.Sum256([]byte(idText + "|" + timeText + "|" + info))
		if _, ok := next[key]; ok {
			return nil
		}
		next[key] = struct{}{}
		_, dup := previous[key]
		if dup {
			return nil
		}
		id, _ := strconv.ParseInt(idText, 10, 64)
		ev := TraceEvent{
			Engine: EngineMySQL, Kind: KindSQL, At: time.Now(),
			DurationMS: parseF(timeText) * 1000,
			SPID:       id, SessionID: idText,
			Database:   strings.TrimSpace(multiDBField(cols, row, 3, "DB")),
			ClientHost: strings.TrimSpace(multiDBField(cols, row, 2, "HOST")),
			Login:      strings.TrimSpace(multiDBField(cols, row, 1, "USER")),
			WaitType:   strings.TrimSpace(multiDBField(cols, row, 6, "STATE")),
			SQL:        info,
			Raw: map[string]string{
				"state":   strings.TrimSpace(multiDBField(cols, row, 6, "STATE")),
				"command": strings.TrimSpace(multiDBField(cols, row, 4, "COMMAND")),
				"time":    timeText,
			},
		}
		ev.Fingerprint = Fingerprint(ev)
		out = append(out, ev)
		return nil
	})
	if err != nil {
		if hint := mysqlPermissionHint(err); hint != "" {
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
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.running || gen != e.generation {
		return nil, nil
	}
	e.seen = next
	for i := range out {
		e.seq++
		out[i].ID = "my:" + strconv.FormatInt(e.seq, 10)
	}
	return out, nil
}
