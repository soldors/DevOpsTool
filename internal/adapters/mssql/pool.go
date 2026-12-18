package mssql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os/user"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

const (
	maxPoolCount     = 32
	maxPoolOpenConns = 4
	maxPoolIdleConns = 2
)

type poolIdentity struct {
	endpoint, database, tls, authMode, principal, credential string
	intent, tunnel                                           string
}

type poolEntry struct {
	db       *sql.DB
	identity poolIdentity
	lastUsed uint64
}

type poolScopeState struct {
	credential string
	pending    int
}

var (
	poolMu         sync.Mutex
	pools          = map[string]*poolEntry{}
	poolScopes     = map[string]*poolScopeState{}
	poolUseSeq     uint64
	poolGeneration uint64
	openPoolDB     = func(dsn string) (*sql.DB, error) { return sql.Open(driverName, dsn) }
	windowsOnce    sync.Once
	windowsID      string
)

func poolKey(t core.Target, s core.Secrets) (string, error) {
	spec, err := resolveConnectionSpec(t, s)
	if err != nil {
		return "", err
	}
	return identityKey(identityFor(spec)), nil
}

func identityFor(spec connectionSpec) poolIdentity {
	identity := poolIdentity{endpoint: strings.ToLower(spec.server), database: spec.database,
		tls: spec.encrypt + "/" + spec.trust, authMode: "sql", principal: spec.user,
		credential: hashParts("sql-password", spec.password), intent: spec.applicationIntent(),
		tunnel: spec.tunnel}
	if spec.integrated {
		identity.authMode = "windows-integrated"
		identity.principal = windowsPrincipal()
		identity.credential = "process-token"
	}
	return identity
}

func windowsPrincipal() string {
	windowsOnce.Do(func() {
		if current, err := user.Current(); err == nil && current.Username != "" {
			windowsID = current.Username
		} else {
			windowsID = "current-process"
		}
	})
	return windowsID
}

func identityKey(identity poolIdentity) string {
	return hashParts(identity.endpoint, identity.database, identity.tls, identity.authMode, identity.principal, identity.credential, identity.intent, identity.tunnel)
}

func hashParts(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(h, "%d:", len(part))
		_, _ = h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func samePoolScope(a, b poolIdentity) bool {
	return a.endpoint == b.endpoint && a.database == b.database && a.tls == b.tls &&
		a.authMode == b.authMode && a.principal == b.principal && a.tunnel == b.tunnel
}

func poolScopeKey(identity poolIdentity) string {
	return hashParts("pool-scope", identity.endpoint, identity.database, identity.tls, identity.authMode, identity.principal, identity.tunnel)
}

func prunePoolScopeLocked(scope string, state *poolScopeState) {
	if state.pending != 0 || poolScopes[scope] != state {
		return
	}
	for _, entry := range pools {
		if poolScopeKey(entry.identity) == scope {
			return
		}
	}
	delete(poolScopes, scope)
}

func pooledDB(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	spec, err := resolveConnectionSpec(t, s)
	if err != nil {
		return nil, err
	}
	identity := identityFor(spec)
	key := identityKey(identity)
	scope := poolScopeKey(identity)
	poolMu.Lock()
	if entry, ok := pools[key]; ok {
		poolUseSeq++
		entry.lastUsed = poolUseSeq
		poolMu.Unlock()
		return entry.db, nil
	}
	state := poolScopes[scope]
	if state == nil {
		state = &poolScopeState{}
		poolScopes[scope] = state
	}
	state.credential = identity.credential
	state.pending++
	generation := poolGeneration
	poolMu.Unlock()

	var db *sql.DB
	if spec.tunnel != "" {
		db, err = openTunnelDB(t, spec.dsn())
	} else {
		db, err = openPoolDB(spec.dsn())
	}
	if err != nil {
		poolMu.Lock()
		state.pending--
		prunePoolScopeLocked(scope, state)
		poolMu.Unlock()
		return nil, classify(err, "mssql.connect", s)
	}
	db.SetMaxOpenConns(maxPoolOpenConns)
	db.SetMaxIdleConns(maxPoolIdleConns)
	db.SetConnMaxIdleTime(60 * time.Second)
	db.SetConnMaxLifetime(10 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		poolMu.Lock()
		state.pending--
		prunePoolScopeLocked(scope, state)
		poolMu.Unlock()
		return nil, classify(err, "mssql.connect", s)
	}

	poolMu.Lock()
	state.pending--
	if generation != poolGeneration {
		prunePoolScopeLocked(scope, state)
		poolMu.Unlock()
		_ = db.Close()
		return nil, core.NewError(core.ErrState, "mssql.connect", "连接池已关闭，请重试", nil)
	}
	if err := ctx.Err(); err != nil {
		prunePoolScopeLocked(scope, state)
		poolMu.Unlock()
		_ = db.Close()
		return nil, classify(err, "mssql.connect", s)
	}
	if existing, ok := pools[key]; ok {
		poolUseSeq++
		existing.lastUsed = poolUseSeq
		prunePoolScopeLocked(scope, state)
		poolMu.Unlock()
		_ = db.Close()
		return existing.db, nil
	}
	if state.credential != identity.credential {
		prunePoolScopeLocked(scope, state)
		poolMu.Unlock()
		_ = db.Close()
		return nil, core.NewError(core.ErrAuth, "mssql.connect", "凭据已轮换，请重新解析后重试", nil)
	}
	var retired []*sql.DB
	for existingKey, entry := range pools {
		if samePoolScope(entry.identity, identity) && entry.identity.credential != identity.credential {
			delete(pools, existingKey)
			retired = append(retired, entry.db)
		}
	}
	evictedScope := ""
	if len(pools) >= maxPoolCount {
		oldestKey, oldestSeq := "", ^uint64(0)
		for existingKey, entry := range pools {
			if entry.lastUsed < oldestSeq {
				oldestKey, oldestSeq = existingKey, entry.lastUsed
			}
		}
		if entry, ok := pools[oldestKey]; ok {
			delete(pools, oldestKey)
			retired = append(retired, entry.db)
			evictedScope = poolScopeKey(entry.identity)
		}
	}
	poolUseSeq++
	pools[key] = &poolEntry{db: db, identity: identity, lastUsed: poolUseSeq}
	if evictedScope != "" {
		if evictedState := poolScopes[evictedScope]; evictedState != nil {
			prunePoolScopeLocked(evictedScope, evictedState)
		}
	}
	poolMu.Unlock()
	closePoolDBs(retired)
	return db, nil
}

func discardPool(t core.Target, s core.Secrets, db *sql.DB) {
	spec, err := resolveConnectionSpec(t, s)
	if err != nil {
		return
	}
	identity := identityFor(spec)
	key := identityKey(identity)
	scope := poolScopeKey(identity)
	poolMu.Lock()
	if entry, ok := pools[key]; ok && entry.db == db {
		delete(pools, key)
	}
	if state := poolScopes[scope]; state != nil {
		prunePoolScopeLocked(scope, state)
	}
	poolMu.Unlock()
	if db != nil {
		_ = db.Close()
	}
}

func closePools() {
	poolMu.Lock()
	poolGeneration++
	retired := make([]*sql.DB, 0, len(pools))
	for key, entry := range pools {
		retired = append(retired, entry.db)
		delete(pools, key)
	}
	for scope, state := range poolScopes {
		if state.pending == 0 {
			delete(poolScopes, scope)
		}
	}
	poolMu.Unlock()
	closePoolDBs(retired)
}

func closePoolDBs(databases []*sql.DB) {
	for _, db := range databases {
		_ = db.Close()
	}
}

// Close 回收进程内 MSSQL 查询池；不中断已执行查询，在途连接归还后关闭。
func (a *Adapter) Close() {
	closePools()
}

type poolStats struct {
	Count, Open, Idle, InUse int
}

func poolSnapshot() poolStats {
	poolMu.Lock()
	defer poolMu.Unlock()
	stats := poolStats{Count: len(pools)}
	for _, entry := range pools {
		dbStats := entry.db.Stats()
		stats.Open += dbStats.OpenConnections
		stats.Idle += dbStats.Idle
		stats.InUse += dbStats.InUse
	}
	return stats
}
