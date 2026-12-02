package sqlstore

// history.go · SQL 执行历史的 JSONL 追加存储与 2500→2000 压缩。

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type HistoryStatus string

const (
	HistorySuccess   HistoryStatus = "success"
	HistoryError     HistoryStatus = "error"
	HistoryBlockedRO HistoryStatus = "blocked_ro"
	HistoryCanceled  HistoryStatus = "canceled"
)

type SQLHistoryEntry struct {
	ID           string        `json:"id"`
	ExecutedAt   time.Time     `json:"executed_at"`
	ConnID       string        `json:"conn_id"`
	ConnName     string        `json:"conn_name"`
	Dialect      string        `json:"dialect"`
	Database     string        `json:"database"`
	SQL          string        `json:"sql"`
	Truncated    bool          `json:"truncated,omitempty"`
	Status       HistoryStatus `json:"status"`
	DurationMs   int64         `json:"duration_ms"`
	RowCount     int64         `json:"row_count"`
	AffectedRows int64         `json:"affected_rows"`
	ErrorMsg     string        `json:"error_msg,omitempty"`
	TabTitle     string        `json:"tab_title,omitempty"`
	RoutineKey   string        `json:"routine_key,omitempty"`
}

const (
	historyMaxSQLBytes = 64 * 1024
	historyLimit       = 2000
	historyCompactAt   = 2500
)

type SQLHistoryStore struct {
	mu      sync.Mutex
	path    string
	entries []SQLHistoryEntry
}

func OpenHistory(path string) *SQLHistoryStore {
	s := &SQLHistoryStore{path: path}
	s.entries = s.load()
	if len(s.entries) > historyLimit {
		s.entries = s.entries[len(s.entries)-historyLimit:]
		if err := s.rewriteLocked(); err != nil {
			_ = err
		}
	}
	return s
}

func (s *SQLHistoryStore) load() []SQLHistoryEntry {
	f, err := os.Open(s.path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []SQLHistoryEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e SQLHistoryEntry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue // 单行损坏不阻断历史加载
		}
		out = append(out, e)
	}
	return out
}

func truncateSQL(sql string) (string, bool) {
	if len(sql) <= historyMaxSQLBytes {
		return sql, false
	}
	// 64KB 内安全截断，避免 JSONL 单行无限膨胀。
	cut := historyMaxSQLBytes - 64
	for cut > 0 && (sql[cut]&0xC0) == 0x80 {
		cut--
	}
	return sql[:cut] + "\n-- [truncated]", true
}

func (s *SQLHistoryStore) Append(e SQLHistoryEntry) error {
	e.SQL = strings.TrimSpace(e.SQL)
	if e.SQL == "" {
		return nil
	}
	if e.ExecutedAt.IsZero() {
		e.ExecutedAt = time.Now().UTC()
	}
	if e.ID == "" {
		e.ID = fmt.Sprintf("h-%d", time.Now().UnixNano())
	}
	e.SQL, e.Truncated = truncateSQL(e.SQL)
	if e.Status == "" {
		e.Status = HistorySuccess
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = append(s.entries, e)
	if err := s.appendLineLocked(e); err != nil {
		return err
	}
	if len(s.entries) >= historyCompactAt {
		if len(s.entries) > historyLimit {
			s.entries = s.entries[len(s.entries)-historyLimit:]
		}
		return s.rewriteLocked()
	}
	return nil
}

func (s *SQLHistoryStore) appendLineLocked(e SQLHistoryEntry) error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(raw, '\n'))
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

func (s *SQLHistoryStore) Entries() []SQLHistoryEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]SQLHistoryEntry(nil), s.entries...)
	return out
}

func (s *SQLHistoryStore) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func (s *SQLHistoryStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			return s.rewriteLocked()
		}
	}
	return nil
}

func (s *SQLHistoryStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
	return s.rewriteLocked()
}

func (s *SQLHistoryStore) rewriteLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, e := range s.entries {
		raw, err := json.Marshal(e)
		if err != nil {
			continue
		}
		if _, err := w.Write(append(raw, '\n')); err != nil {
			f.Close()
			os.Remove(tmp)
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
