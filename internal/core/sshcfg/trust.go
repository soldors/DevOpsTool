// Package sshcfg 实现 SSH 主机信任的持久化（G17）。
//
// 状态语义（冻结）：
//   - TrustUnknown：首次连接，主机指纹未记录；UI 展示指纹并请求确认。
//   - TrustConfirmed：已确认且指纹匹配。
//   - TrustChanged：已确认但指纹与记录不符（服务器密钥变化），拒绝连接。
//
// 存储与 assets/credentials 相同：JSON 版本信封 + 临时文件原子重命名。
package sshcfg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// TrustState 是主机信任状态。
type TrustState string

const (
	TrustUnknown   TrustState = "unknown"
	TrustConfirmed TrustState = "confirmed"
	TrustChanged   TrustState = "changed"
)

// Record 是一条已确认的主机指纹。
type Record struct {
	Host        string    `json:"host"` // 归一化 "host:port"
	Algorithm   string    `json:"algorithm"`
	Fingerprint string    `json:"fingerprint"` // "SHA256:..."
	AddedAt     time.Time `json:"addedAt"`
	ReConfirmed bool      `json:"reConfirmed,omitempty"` // G34：变更指纹经人工核验确认
}

type envelope struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}

// Store 是主机信任存储。
type Store struct {
	mu          sync.Mutex
	path        string
	records     map[string]Record
	persisted   map[string]Record
	pendings    map[string]pendingEntry // 待确认指纹（仅内存，G34）
	replaceFile func(from, to string) error
}

// NormalizeHost 归一化主机键（G33）：
//   - IPv4/域名：host:port；IPv6（含冒号）：[host]:port，已带方括号先剥除；
//   - 端口 <=0 补默认 22；同主机的 IPv4/IPv6/显式与默认端口产生一致键。
func NormalizeHost(host string, port int) string {
	h := strings.TrimSpace(host)
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	if port <= 0 {
		port = 22
	}
	if strings.Contains(h, ":") { // IPv6
		return "[" + h + "]:" + strconv.Itoa(port)
	}
	return h + ":" + strconv.Itoa(port)
}

// Open 打开（或首次创建）信任存储。
func Open(path string) (*Store, error) {
	s := &Store{
		path:        path,
		records:     make(map[string]Record),
		persisted:   make(map[string]Record),
		replaceFile: os.Rename,
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "sshcfg.open", "无法读取主机信任文件", err)
	}
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil || probe.Version == nil || *probe.Version > 1 {
		return nil, core.NewError(core.ErrStorage, "sshcfg.parse",
			"主机信任文件损坏或版本不受支持", err)
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, core.NewError(core.ErrStorage, "sshcfg.parse", "主机信任文件损坏", err)
	}
	for _, rec := range env.Records {
		s.records[rec.Host] = rec
	}
	s.persisted = clone(s.records)
	return s, nil
}

// Check 返回主机的信任状态与已记录指纹（未知时为零值）。
func (s *Store) Check(host string, port int) (TrustState, Record) {
	key := NormalizeHost(host, port)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[key]
	if !ok {
		return TrustUnknown, Record{}
	}
	return TrustConfirmed, rec
}

// Verify 比对当前指纹与记录，返回信任状态。
func (s *Store) Verify(host string, port int, algorithm, fingerprint string) TrustState {
	state, rec := s.Check(host, port)
	if state == TrustUnknown {
		return TrustUnknown
	}
	if rec.Algorithm != algorithm || rec.Fingerprint != fingerprint {
		return TrustChanged
	}
	return TrustConfirmed
}

// Confirm 记录（首次）或更新（密钥变更后用户重新确认）主机指纹。
func (s *Store) Confirm(host string, port int, algorithm, fingerprint string) error {
	if strings.TrimSpace(host) == "" || strings.TrimSpace(fingerprint) == "" {
		return core.NewError(core.ErrInvalid, "sshcfg.confirm", "主机或指纹为空", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := Record{
		Host:        NormalizeHost(host, port),
		Algorithm:   algorithm,
		Fingerprint: fingerprint,
		AddedAt:     time.Now().UTC().Truncate(time.Second),
	}
	next := clone(s.records)
	next[rec.Host] = rec
	if err := s.writeAll(next); err != nil {
		s.records = clone(s.persisted)
		return err
	}
	s.records = next
	return nil
}

// Revoke 移除已确认主机（用户主动不信任）。
func (s *Store) Revoke(host string, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := NormalizeHost(host, port)
	if _, ok := s.records[key]; !ok {
		return core.NewError(core.ErrNotFound, "sshcfg.revoke", "该主机未在信任列表", nil)
	}
	next := clone(s.records)
	delete(next, key)
	if err := s.writeAll(next); err != nil {
		s.records = clone(s.persisted)
		return err
	}
	s.records = next
	return nil
}

// List 返回全部信任记录。
func (s *Store) List() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0, len(s.records))
	for _, rec := range s.records {
		out = append(out, rec)
	}
	return out
}

func (s *Store) writeAll(records map[string]Record) error {
	list := make([]Record, 0, len(records))
	for _, rec := range records {
		list = append(list, rec)
	}
	data, err := json.MarshalIndent(envelope{Version: 1, Records: list}, "", "  ")
	if err != nil {
		return core.NewError(core.ErrStorage, "sshcfg.write", "信任记录序列化失败", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return core.NewError(core.ErrStorage, "sshcfg.write", "无法创建目录", err)
	}
	temp, err := os.CreateTemp(dir, ".sshtrust-*")
	if err != nil {
		return core.NewError(core.ErrStorage, "sshcfg.write", "无法创建临时文件", err)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		cleanup()
		return core.NewError(core.ErrStorage, "sshcfg.write", "信任记录写入失败", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "sshcfg.write", "信任记录写入失败", err)
	}
	if err := s.replaceFile(tempName, s.path); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "sshcfg.write", "信任保存失败，旧文件未改动", err)
	}
	s.persisted = clone(records)
	return nil
}

func clone(src map[string]Record) map[string]Record {
	dst := make(map[string]Record, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
