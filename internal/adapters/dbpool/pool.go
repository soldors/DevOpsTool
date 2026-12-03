// Package dbpool provides a small, thread-safe resident *sql.DB cache keyed
// by a caller-supplied identity. It deliberately does not know credentials;
// callers include a DSN hash in the key and evict by ConnID on disconnect.
package dbpool

import (
	"database/sql"
	"sync"
)

type entry struct {
	connID string
	db     *sql.DB
}

type Manager struct {
	mu      sync.Mutex
	entries map[string]entry
}

func New() *Manager { return &Manager{entries: make(map[string]entry)} }

// DB returns the cached DB for key, or opens and stores it. open is only called
// on a miss and while the manager lock is held, preventing duplicate pools.
func (m *Manager) DB(key, connID string, open func() (*sql.DB, error)) (*sql.DB, error) {
	if m == nil {
		return open()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]entry)
	}
	if e, ok := m.entries[key]; ok {
		return e.db, nil
	}
	db, err := open()
	if err != nil {
		return nil, err
	}
	m.entries[key] = entry{connID: connID, db: db}
	return db, nil
}

// Evict closes and removes every pool belonging to connID.
func (m *Manager) Evict(connID string) {
	if m == nil || connID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, e := range m.entries {
		if e.connID == connID {
			_ = e.db.Close()
			delete(m.entries, key)
		}
	}
}

// CloseAll closes every resident pool.
func (m *Manager) CloseAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, e := range m.entries {
		_ = e.db.Close()
		delete(m.entries, key)
	}
}
