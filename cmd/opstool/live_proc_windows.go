package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const procCacheTTL = 45 * time.Second

type procCacheEntry[T any] struct {
	value   T
	expires time.Time
}

type procCacheKey struct {
	target     core.Target
	credential [sha256.Size]byte
	request    browse.ProcRequest
}

func procMetadataKey(t core.Target, s core.Secrets, req browse.ProcRequest) procCacheKey {
	// JSON 对字符串键排序。缓存保留凭据摘要而不保留解密后的凭据。
	encoded, _ := json.Marshal(s)
	return procCacheKey{target: t, credential: sha256.Sum256(encoded), request: req}
}

type procCatalogCache struct {
	mu         sync.Mutex
	generation uint64
	lists      map[procCacheKey]procCacheEntry[[]browse.ProcSummary]
	params     map[procCacheKey]procCacheEntry[[]browse.ProcParam]
}

func newProcCatalogCache() *procCatalogCache {
	return &procCatalogCache{
		lists:  make(map[procCacheKey]procCacheEntry[[]browse.ProcSummary]),
		params: make(map[procCacheKey]procCacheEntry[[]browse.ProcParam]),
	}
}

func (c *procCatalogCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	clear(c.lists)
	clear(c.params)
}

func procCachePut[T any](entries map[procCacheKey]procCacheEntry[T], key procCacheKey, value T, now time.Time) {
	for key, entry := range entries {
		if !now.Before(entry.expires) {
			delete(entries, key)
		}
	}
	entries[key] = procCacheEntry[T]{value: value, expires: now.Add(procCacheTTL)}
}

func (b *liveWorkbench) procDebugTarget(ctx context.Context, assetID, database, schema string) (core.Target, core.Secrets, error) {
	if b == nil || b.assets == nil || b.creds == nil {
		return core.Target{}, nil, core.NewError(core.ErrState, "proc.target", "连接服务未就绪", nil)
	}
	rec, ok := b.assets.Get(core.AssetID(assetID))
	if !ok {
		return core.Target{}, nil, core.NewError(core.ErrNotFound, "proc.target", "连接不存在", nil)
	}
	target := rec.Target()
	target.Database = firstNonEmpty(database, target.Database)
	target.Schema = schema
	secrets, err := b.creds.Resolve(ctx, target.CredentialRef)
	return target, secrets, err
}

func (b *liveWorkbench) ListProcedures(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcSummary, error) {
	reader := b.procReaders[t.Driver]
	if reader == nil {
		return nil, core.NewError(core.ErrInvalid, "proc.list", "当前驱动不支持过程列举", nil)
	}
	c := b.procCache
	key := procMetadataKey(t, s, req)
	c.mu.Lock()
	entry, found := c.lists[key]
	generation := c.generation
	c.mu.Unlock()
	if found && time.Now().Before(entry.expires) {
		return entry.value, nil
	}
	var procs []browse.ProcSummary
	var params map[browse.ProcSummary][]browse.ProcParam
	var err error
	if bulk, ok := reader.(browse.ProcCatalogWithParams); ok {
		procs, params, err = bulk.ListProceduresWithParams(ctx, t, s, req)
	} else {
		procs, err = reader.ListProcedures(ctx, t, s, req)
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation == generation && ctx.Err() == nil {
		procCachePut(c.lists, key, procs, now)
		for proc, fields := range params {
			paramKey := key
			paramKey.request.OID = proc.OID
			paramKey.request.Schema, paramKey.request.Package, paramKey.request.Name = proc.Schema, proc.Package, proc.Name
			procCachePut(c.params, paramKey, fields, now)
		}
	}
	return procs, nil
}

func (c *procCatalogCache) forgetParams(key procCacheKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++ // prevent in-flight prefetch from repopulating this entry
	delete(c.params, key)
}

func (b *liveWorkbench) ProcedureParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcParam, error) {
	reader := b.procReaders[t.Driver]
	if reader == nil {
		return nil, core.NewError(core.ErrInvalid, "proc.params", "当前驱动不支持过程参数解析", nil)
	}
	c := b.procCache
	key := procMetadataKey(t, s, req)
	c.mu.Lock()
	entry, found := c.params[key]
	generation := c.generation
	c.mu.Unlock()
	if found && time.Now().Before(entry.expires) {
		return entry.value, nil
	}
	params, err := reader.ProcedureParams(ctx, t, s, req)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation == generation && ctx.Err() == nil {
		procCachePut(c.params, key, params, time.Now())
	}
	return params, nil
}
