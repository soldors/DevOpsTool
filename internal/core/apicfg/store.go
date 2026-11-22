package apicfg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

const currentVersion = 1

type envelope struct {
	Version      int           `json:"version"`
	Collections  []Collection  `json:"collections"`
	Environments []Environment `json:"environments"`
	Requests     []Request     `json:"requests"`
}

// Store 是 API 配置的版本化本地存储（与 assets 相同的原子写入策略）。
type Store struct {
	mu          sync.Mutex
	path        string
	colls       map[string]Collection
	envs        map[string]Environment
	reqs        map[string]Request
	persisted   envelope
	replaceFile func(from, to string) error
}

// Open 加载配置；文件缺失视为首次打开。
func Open(path string) (*Store, error) {
	s := &Store{
		path:        path,
		colls:       make(map[string]Collection),
		envs:        make(map[string]Environment),
		reqs:        make(map[string]Request),
		replaceFile: os.Rename,
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "apicfg.open", "无法读取 API 配置文件", err)
	}
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, core.NewError(core.ErrStorage, "apicfg.parse", "API 配置文件损坏", err)
	}
	// 版本兼容链：version 缺失 = v0（G15 之前的旧配置，字段与 v1 相同）；
	// v1 = 当前。高于 currentVersion 拒绝以保护数据，迁移函数按版本逐级补齐。
	if probe.Version != nil && *probe.Version > currentVersion {
		return nil, core.NewError(core.ErrStorage, "apicfg.parse",
			fmt.Sprintf("API 配置文件版本 %d 不受支持，请升级程序", *probe.Version), nil)
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, core.NewError(core.ErrStorage, "apicfg.parse", "API 配置文件损坏", err)
	}
	if probe.Version == nil || *probe.Version < currentVersion {
		env.Version = currentVersion // v0 → v1 迁移（当前字段一致，直接沿用）
	}
	for _, c := range env.Collections {
		s.colls[c.ID] = c
	}
	for _, e := range env.Environments {
		s.envs[e.ID] = e
	}
	for _, r := range env.Requests {
		s.reqs[r.ID] = r
	}
	s.persisted = env
	return s, nil
}

// Reload 从磁盘重新加载（重启恢复语义）；失败时内存保持不变。
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.colls = make(map[string]Collection)
		s.envs = make(map[string]Environment)
		s.reqs = make(map[string]Request)
		return nil
	}
	if err != nil {
		return core.NewError(core.ErrStorage, "apicfg.reload", "无法读取 API 配置文件", err)
	}
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil || probe.Version == nil || *probe.Version > currentVersion {
		return core.NewError(core.ErrStorage, "apicfg.reload", "API 配置文件损坏或版本不受支持", err)
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return core.NewError(core.ErrStorage, "apicfg.reload", "API 配置文件损坏", err)
	}
	freshColls := make(map[string]Collection, len(env.Collections))
	for _, c := range env.Collections {
		freshColls[c.ID] = c
	}
	freshEnvs := make(map[string]Environment, len(env.Environments))
	for _, e := range env.Environments {
		freshEnvs[e.ID] = e
	}
	freshReqs := make(map[string]Request, len(env.Requests))
	for _, r := range env.Requests {
		freshReqs[r.ID] = r
	}
	s.colls, s.envs, s.reqs = freshColls, freshEnvs, freshReqs
	return nil
}

// ListCollections 返回按名称排序的集合。
func (s *Store) ListCollections() []Collection {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Collection, 0, len(s.colls))
	for _, c := range s.colls {
		out = append(out, c)
	}
	sortByName(len(out), func(i, j int) bool { return out[i].Name < out[j].Name }, func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// ListEnvironments 返回按名称排序的环境。
func (s *Store) ListEnvironments() []Environment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Environment, 0, len(s.envs))
	for _, e := range s.envs {
		out = append(out, e)
	}
	sortByName(len(out), func(i, j int) bool { return out[i].Name < out[j].Name }, func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// ListRequests 返回指定集合内的请求（按名称排序）。
func (s *Store) ListRequests(collectionID string) []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Request
	for _, r := range s.reqs {
		if r.CollectionID == collectionID {
			out = append(out, r)
		}
	}
	sortByName(len(out), func(i, j int) bool { return out[i].Name < out[j].Name }, func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// GetRequest 按 ID 取请求。
func (s *Store) GetRequest(id string) (Request, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.reqs[id]
	return r, ok
}

// GetEnvironment 按 ID 取环境。
func (s *Store) GetEnvironment(id string) (Environment, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.envs[id]
	return e, ok
}

func sortByName(n int, less func(i, j int) bool, swap func(i, j int)) {
	for i := 1; i < n; i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			swap(j, j-1)
		}
	}
}

// SaveCollection 新建或更新集合；名称唯一。
func (s *Store) SaveCollection(c Collection) error {
	if strings.TrimSpace(c.Name) == "" {
		return core.NewError(core.ErrInvalid, "apicfg.save", "集合名称不能为空", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	existing, exists := s.colls[c.ID]
	if !exists {
		if c.ID == "" {
			c.ID = core.NewID("coll")
		}
		if _, taken := s.colls[c.ID]; taken {
			return core.NewError(core.ErrState, "apicfg.save", "集合 ID 已被占用", nil)
		}
		c.CreatedAt = now
	} else {
		c.CreatedAt = existing.CreatedAt
	}
	c.UpdatedAt = now
	for id, other := range s.colls {
		if id != c.ID && strings.EqualFold(other.Name, c.Name) {
			return core.NewError(core.ErrInvalid, "apicfg.save",
				fmt.Sprintf("集合名称 %q 已存在", c.Name), nil)
		}
	}
	next := s.snapshotEnv()
	next.Collections = appendWith(next.Collections, c)
	return s.writeAll(next, func() {
		s.colls[c.ID] = c
	})
}

// DeleteCollection 删除集合；集合内仍有请求时拒绝。
func (s *Store) DeleteCollection(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.colls[id]; !ok {
		return core.NewError(core.ErrNotFound, "apicfg.delete", "集合不存在", nil)
	}
	for _, r := range s.reqs {
		if r.CollectionID == id {
			return core.NewError(core.ErrState, "apicfg.delete",
				"集合内仍有请求，请先删除或移动", nil)
		}
	}
	next := s.snapshotEnv()
	next.Collections = removeFrom(next.Collections, func(x Collection) bool { return x.ID == id })
	return s.writeAll(next, func() { delete(s.colls, id) })
}

// SaveEnvironment 新建或更新环境；名称唯一，变量键唯一且非空。
func (s *Store) SaveEnvironment(e Environment) error {
	if strings.TrimSpace(e.Name) == "" {
		return core.NewError(core.ErrInvalid, "apicfg.save", "环境名称不能为空", nil)
	}
	seen := map[string]bool{}
	for _, v := range e.Variables {
		if strings.TrimSpace(v.Key) == "" {
			return core.NewError(core.ErrInvalid, "apicfg.save", "变量键不能为空", nil)
		}
		if seen[v.Key] {
			return core.NewError(core.ErrInvalid, "apicfg.save",
				fmt.Sprintf("变量 %q 重复", v.Key), nil)
		}
		seen[v.Key] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	existing, exists := s.envs[e.ID]
	if !exists {
		if e.ID == "" {
			e.ID = core.NewID("env")
		}
		if _, taken := s.envs[e.ID]; taken {
			return core.NewError(core.ErrState, "apicfg.save", "环境 ID 已被占用", nil)
		}
		e.CreatedAt = now
	} else {
		e.CreatedAt = existing.CreatedAt
	}
	e.UpdatedAt = now
	for id, other := range s.envs {
		if id != e.ID && strings.EqualFold(other.Name, e.Name) {
			return core.NewError(core.ErrInvalid, "apicfg.save",
				fmt.Sprintf("环境名称 %q 已存在", e.Name), nil)
		}
	}
	next := s.snapshotEnv()
	next.Environments = appendWith(next.Environments, e)
	return s.writeAll(next, func() { s.envs[e.ID] = e })
}

// DeleteEnvironment 删除环境。
func (s *Store) DeleteEnvironment(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.envs[id]; !ok {
		return core.NewError(core.ErrNotFound, "apicfg.delete", "环境不存在", nil)
	}
	next := s.snapshotEnv()
	next.Environments = removeFrom(next.Environments, func(x Environment) bool { return x.ID == id })
	return s.writeAll(next, func() { delete(s.envs, id) })
}

// ValidateRequest 校验请求结构；未知变量在指定环境下检查（envID 可为空）。
func (s *Store) ValidateRequest(r Request, envID string) error {
	if strings.TrimSpace(r.Name) == "" {
		return core.NewError(core.ErrInvalid, "apicfg.save", "请求名称不能为空", nil)
	}
	switch r.Method {
	case MethodGet, MethodPost, MethodPut, MethodPatch, MethodDelete, MethodHead, MethodOptions:
	default:
		return core.NewError(core.ErrInvalid, "apicfg.save", "HTTP 方法不受支持", nil)
	}
	if strings.TrimSpace(r.URL) == "" {
		return core.NewError(core.ErrInvalid, "apicfg.save", "URL 不能为空", nil)
	}
	switch r.AuthStyle {
	case "", AuthNone, AuthBearer, AuthBasic, AuthAPIKey:
	default:
		return core.NewError(core.ErrInvalid, "apicfg.save", "认证方式不受支持", nil)
	}
	if (r.AuthStyle == AuthBearer || r.AuthStyle == AuthBasic || r.AuthStyle == AuthAPIKey) && r.CredentialRef == "" {
		return core.NewError(core.ErrInvalid, "apicfg.save", "该认证方式需要凭据引用", nil)
	}
	for _, h := range r.Headers {
		if strings.TrimSpace(h.Key) == "" {
			return core.NewError(core.ErrInvalid, "apicfg.save", "请求头键不能为空", nil)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.colls[r.CollectionID]; !ok {
		return core.NewError(core.ErrInvalid, "apicfg.save", "请求必须归属已存在的集合", nil)
	}
	// 变量解析校验只在指定环境时进行（保存模板时允许未解析变量）。
	if envID != "" {
		e, ok := s.envs[envID]
		if !ok {
			return core.NewError(core.ErrNotFound, "apicfg.save", "环境不存在", nil)
		}
		if missing := MissingVars(r.URL, &e); len(missing) > 0 {
			return core.NewError(core.ErrInvalid, "apicfg.save",
				"URL 存在未知变量: {{ "+strings.Join(missing, " }}, {{ ")+" }}", nil)
		}
	}
	return nil
}

// SaveRequest 新建或更新请求（结构校验，不检查变量解析）。
func (s *Store) SaveRequest(r Request) error {
	if err := s.ValidateRequest(r, ""); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	existing, exists := s.reqs[r.ID]
	if !exists {
		if r.ID == "" {
			r.ID = core.NewID("reqcfg")
		}
		if _, taken := s.reqs[r.ID]; taken {
			return core.NewError(core.ErrState, "apicfg.save", "请求 ID 已被占用", nil)
		}
		r.CreatedAt = now
	} else {
		r.CreatedAt = existing.CreatedAt
	}
	r.UpdatedAt = now
	for id, other := range s.reqs {
		if id != r.ID && r.CollectionID == other.CollectionID && strings.EqualFold(other.Name, r.Name) {
			return core.NewError(core.ErrInvalid, "apicfg.save",
				fmt.Sprintf("集合内请求名称 %q 已存在", r.Name), nil)
		}
	}
	next := s.snapshotEnv()
	next.Requests = appendWith(next.Requests, r)
	return s.writeAll(next, func() { s.reqs[r.ID] = r })
}

// DeleteRequest 删除请求。
func (s *Store) DeleteRequest(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.reqs[id]; !ok {
		return core.NewError(core.ErrNotFound, "apicfg.delete", "请求不存在", nil)
	}
	next := s.snapshotEnv()
	next.Requests = removeFrom(next.Requests, func(x Request) bool { return x.ID == id })
	return s.writeAll(next, func() { delete(s.reqs, id) })
}

func (s *Store) snapshotEnv() envelope {
	out := envelope{Version: currentVersion}
	for _, c := range s.colls {
		out.Collections = append(out.Collections, c)
	}
	for _, e := range s.envs {
		out.Environments = append(out.Environments, e)
	}
	for _, r := range s.reqs {
		out.Requests = append(out.Requests, r)
	}
	return out
}

func (s *Store) writeAll(next envelope, apply func()) error {
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return core.NewError(core.ErrStorage, "apicfg.write", "配置序列化失败", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return core.NewError(core.ErrStorage, "apicfg.write", "无法创建配置目录", err)
	}
	temp, err := os.CreateTemp(dir, ".apicfg-*")
	if err != nil {
		return core.NewError(core.ErrStorage, "apicfg.write", "无法创建临时文件", err)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		cleanup()
		return core.NewError(core.ErrStorage, "apicfg.write", "配置写入失败", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "apicfg.write", "配置写入失败", err)
	}
	if err := s.replaceFile(tempName, s.path); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "apicfg.write", "配置保存失败，旧文件未改动", err)
	}
	apply()
	return nil
}

func appendWith[T any](list []T, item T) []T {
	for i := range list {
		if idOf(list[i]) == idOf(item) {
			list[i] = item
			return list
		}
	}
	return append(list, item)
}

func removeFrom[T any](list []T, match func(T) bool) []T {
	out := list[:0]
	for _, item := range list {
		if !match(item) {
			out = append(out, item)
		}
	}
	return out
}

func idOf(v any) string {
	switch x := v.(type) {
	case Collection:
		return x.ID
	case Environment:
		return x.ID
	case Request:
		return x.ID
	}
	return ""
}
