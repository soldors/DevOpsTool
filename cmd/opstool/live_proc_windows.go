package main

// live_proc_windows.go · 存储过程清单/参数查询服务（带 5s 超时与按 (ConnID,DB,Schema) 短时缓存）。

import (
	"context"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// procCatalogCache 缓存过程清单与参数，键为阶段+目标。
type procCatalogCache struct {
	mu     sync.Mutex
	list   map[string]procCacheEntry[[2]any]
	params map[string]procCacheEntry[[2]any]
}

type procCacheEntry[T any] struct {
	val any
	exp time.Time
}

func newProcCatalogCache() *procCatalogCache {
	return &procCatalogCache{list: map[string]procCacheEntry[[2]any]{}, params: map[string]procCacheEntry[[2]any]{}}
}

const procCacheTTL = 45 * time.Second

func procListKey(t core.Target, req browse.ProcRequest) string {
	return string(t.AssetID) + "\x1f" + string(t.Driver) + "\x1f" + strings.TrimSpace(req.Database) + "\x1f" + strings.TrimSpace(req.Schema)
}

func procParamsKey(t core.Target, req browse.ProcRequest) string {
	return procListKey(t, req) + "\x1f" + req.Package + "\x1f" + req.Name
}

// Invalidate 清空全部缓存（弹窗「刷新」）。
func (c *procCatalogCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.list = map[string]procCacheEntry[[2]any]{}
	c.params = map[string]procCacheEntry[[2]any]{}
	c.mu.Unlock()
}

// ListProcedures 返回当前库/Schema 下存储过程清单，5s 超时，短时缓存。
func (b *liveWorkbench) ListProcedures(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcSummary, error) {
	reader := b.procReaders[t.Driver]
	if reader == nil {
		return nil, core.NewError(core.ErrInvalid, "proc.list", "当前驱动不支持过程列举", nil)
	}
	key := procListKey(t, req)
	if cached, ok := b.procCache.getList(key); ok {
		return cached, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	procs, err := reader.ListProcedures(cctx, t, s, req)
	if err != nil {
		return nil, err
	}
	b.procCache.putList(key, procs)
	return procs, nil
}

// ProcedureParams 返回指定过程参数，5s 超时，短时缓存。
func (b *liveWorkbench) ProcedureParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcParam, error) {
	reader := b.procReaders[t.Driver]
	if reader == nil {
		return nil, core.NewError(core.ErrInvalid, "proc.params", "当前驱动不支持过程参数解析", nil)
	}
	key := procParamsKey(t, req)
	if cached, ok := b.procCache.getParams(key); ok {
		return cached, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	params, err := reader.ProcedureParams(cctx, t, s, req)
	if err != nil {
		return nil, err
	}
	b.procCache.putParams(key, params)
	return params, nil
}

func (c *procCatalogCache) getList(key string) ([]browse.ProcSummary, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.list[key]
	if !ok || time.Now().After(e.exp) {
		return nil, false
	}
	v, _ := e.val.([]browse.ProcSummary)
	return v, true
}

func (c *procCatalogCache) putList(key string, v []browse.ProcSummary) {
	c.mu.Lock()
	c.list[key] = procCacheEntry[[2]any]{val: v, exp: time.Now().Add(procCacheTTL)}
	c.mu.Unlock()
}

func (c *procCatalogCache) getParams(key string) ([]browse.ProcParam, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.params[key]
	if !ok || time.Now().After(e.exp) {
		return nil, false
	}
	v, _ := e.val.([]browse.ProcParam)
	return v, true
}

func (c *procCatalogCache) putParams(key string, v []browse.ProcParam) {
	c.mu.Lock()
	c.params[key] = procCacheEntry[[2]any]{val: v, exp: time.Now().Add(procCacheTTL)}
	c.mu.Unlock()
}

