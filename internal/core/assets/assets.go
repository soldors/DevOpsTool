// Package assets 实现连接资产的校验与版本化本地存储。
//
// 契约（G02）：资产有稳定 ID、名称、环境、驱动、主机、端口、默认库、
// 凭据引用与只读设置；名称唯一（大小写不敏感）；文件带版本号，支持
// 迁移与未知版本拒绝；写入使用临时文件 + 原子重命名，失败后保留旧快照。
package assets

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

// currentVersion 是当前文件格式版本。迁移链支持从旧版本升级；
// 高于 currentVersion 的文件视为未知版本，拒绝读写以保护数据。
const currentVersion = 1

// Record 是一条连接资产的持久化形态。
type Record struct {
	ID                core.AssetID       `json:"id"`
	Name              string             `json:"name"`
	Environment       core.Environment   `json:"environment"`
	Driver            core.Driver        `json:"driver"`
	Host              string             `json:"host"`
	Port              int                `json:"port"`
	Database          string             `json:"database"`
	SSHTunnelHostID   string             `json:"sshTunnelHostId,omitempty"`
	TLSMode           string             `json:"tlsMode,omitempty"`
	OracleConnectMode string             `json:"oracle_connect_mode,omitempty"`
	OracleRole        string             `json:"oracle_role,omitempty"`
	CredentialRef     core.CredentialRef `json:"credentialRef,omitempty"`
	ReadOnly          bool               `json:"readOnly"`
	ReadOnlyLocked    bool               `json:"readOnlyLocked,omitempty"`
	CreatedAt         time.Time          `json:"createdAt"`
	UpdatedAt         time.Time          `json:"updatedAt"`
}

// Target 把资产转成执行用的目标快照。
func (r Record) Target() core.Target {
	return core.Target{
		AssetID:     r.ID,
		AssetName:   r.Name,
		Environment: r.Environment,
		Driver:      r.Driver,
		Host:        r.Host,
		Port:        r.Port,
		Database:    r.Database,
		TLSMode:     r.TLSMode, SSHTunnelHostID: r.SSHTunnelHostID,
		CredentialRef:     r.CredentialRef,
		ReadOnly:          r.ReadOnly || r.ReadOnlyLocked,
		OracleConnectMode: r.OracleConnectMode,
		OracleRole:        r.OracleRole,
	}
}

// isNamedPipeHost 判断是否为 SQL Server 命名管道地址（np:\\.\pipe\... 或 \\.\pipe\...）。
func isNamedPipeHost(driver core.Driver, host string) bool {
	if driver != core.DriverMSSQL {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(host))
	return strings.HasPrefix(lower, `np:\\`) || strings.HasPrefix(lower, `\\.\pipe\`) || strings.Contains(lower, `\pipe\`)
}

// supportedDrivers 是当前版本可创建的驱动；后续轮次扩展。
var supportedDrivers = map[core.Driver]bool{
	core.DriverPostgres: true,
	core.DriverMSSQL:    true,
	core.DriverMySQL:    true,
	core.DriverOracle:   true,
}

type envelope struct {
	Version int      `json:"version"`
	Assets  []Record `json:"assets"`
}

// Store 是加载于一个 JSON 文件的资产集合，goroutine 安全。
type Store struct {
	mu        sync.Mutex
	path      string
	records   map[core.AssetID]Record
	persisted map[core.AssetID]Record // 最近一次成功写入磁盘的快照
	// replaceFile 供测试注入写失败；生产实现为 os.Rename。
	replaceFile func(from, to string) error
}

// Open 加载资产文件。文件不存在视为首次打开，返回空存储；
// 损坏或版本不受支持时返回分类错误，且不改动原文件。
func Open(path string) (*Store, error) {
	s := &Store{
		path:        path,
		records:     make(map[core.AssetID]Record),
		persisted:   make(map[core.AssetID]Record),
		replaceFile: os.Rename,
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "assets.open",
			"无法读取连接资产文件", err)
	}
	records, err := parse(data)
	if err != nil {
		return nil, err
	}
	for _, r := range records {
		s.records[r.ID] = r
	}
	s.persisted = cloneMap(s.records)
	return s, nil
}

// parse 解析并迁移到当前版本。旧版本数据在内存中升级，
// 下一次保存时以新格式落盘。
func parse(data []byte) ([]Record, error) {
	var probe struct {
		Version *int `json:"version"`
	}
	probeErr := json.Unmarshal(data, &probe)
	if probeErr != nil || probe.Version == nil {
		// 旧格式：不带版本信封的裸数组（信封探测失败也可能是裸数组）。
		var legacy []Record
		if legacyErr := json.Unmarshal(data, &legacy); legacyErr == nil {
			return legacy, nil // 版本 0 → 当前版本无字段变化，直接沿用
		}
		detail := legacyParseError(data)
		return nil, core.NewError(core.ErrStorage, "assets.parse",
			"连接资产文件损坏，无法解析", detail)
	}
	if *probe.Version > currentVersion {
		return nil, core.NewError(core.ErrStorage, "assets.parse",
			fmt.Sprintf("连接资产文件版本 %d 不受支持，请升级程序或检查文件来源", *probe.Version), nil)
	}
	if *probe.Version < currentVersion {
		// 迁移链：目前 v0/v1 字段一致，将来在此按版本逐级升级。
	}
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, core.NewError(core.ErrStorage, "assets.parse",
			"连接资产文件损坏，无法解析", err)
	}
	return env.Assets, nil
}

// legacyParseError 返回更具体的解析失败原因（优先信封探测错误）。
func legacyParseError(data []byte) error {
	var legacy []Record
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	return nil
}

// List 返回按名称排序的全部资产副本。
func (s *Store) List() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0, len(s.records))
	for _, r := range s.records {
		out = append(out, r)
	}
	for i := 1; i < len(out); i++ { // 稳定排序，数量小，直接插入排序
		for j := i; j > 0 && out[j].Name < out[j-1].Name; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Get 按 ID 查找。
func (s *Store) Get(id core.AssetID) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	return r, ok
}

// FindByName 按名称查找（大小写不敏感）。
func (s *Store) FindByName(name string) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.records {
		if strings.EqualFold(r.Name, name) {
			return r, true
		}
	}
	return Record{}, false
}

// Validate 校验单条资产的结构有效性，返回分类错误（ErrInvalid）。
func Validate(r Record) error {
	if r.ReadOnlyLocked && !r.ReadOnly {
		return core.NewError(core.ErrInvalid, "assets.validate", "锁定只读的连接不可配置为可写", nil)
	}
	if strings.TrimSpace(r.Name) == "" {
		return core.NewError(core.ErrInvalid, "assets.validate", "连接名称不能为空", nil)
	}
	switch r.Environment {
	case core.EnvProduction, core.EnvTesting, core.EnvDevelopment, core.EnvCustom:
	default:
		return core.NewError(core.ErrInvalid, "assets.validate", "环境标识不受支持", nil)
	}
	if !supportedDrivers[r.Driver] {
		return core.NewError(core.ErrInvalid, "assets.validate", "驱动类型不受支持", nil)
	}
	if strings.TrimSpace(r.Host) == "" {
		return core.NewError(core.ErrInvalid, "assets.validate", "主机地址不能为空", nil)
	}
	if isNamedPipeHost(r.Driver, r.Host) {
		// 本机 SQL Server 命名管道：允许反斜杠、$、点与连字符，禁止空白与控制字符。
		if strings.ContainsAny(r.Host, " \t\r\n\x00") {
			return core.NewError(core.ErrInvalid, "assets.validate", "命名管道地址含非法字符", nil)
		}
	} else if strings.ContainsAny(r.Host, ",@/\\ \t\r\n\x00") {
		return core.NewError(core.ErrInvalid, "assets.validate", "主机地址含非法字符", nil)
	}
	if r.Port < 1 || r.Port > 65535 {
		return core.NewError(core.ErrInvalid, "assets.validate", "端口必须在 1-65535 之间", nil)
	}
	if strings.ContainsAny(r.Name, "\x00\r\n") {
		return core.NewError(core.ErrInvalid, "assets.validate", "连接名称含非法字符", nil)
	}
	if r.Driver == core.DriverOracle {
		if strings.TrimSpace(r.Database) == "" {
			return core.NewError(core.ErrInvalid, "assets.validate", "Oracle 服务名或 SID 不能为空", nil)
		}
		switch strings.ToLower(strings.TrimSpace(r.OracleConnectMode)) {
		case "", "service_name", "sid":
		default:
			return core.NewError(core.ErrInvalid, "assets.validate", "Oracle 连接方式不受支持", nil)
		}
		switch strings.ToLower(strings.TrimSpace(r.OracleRole)) {
		case "", "normal", "sysdba", "sysoper":
		default:
			return core.NewError(core.ErrInvalid, "assets.validate", "Oracle 连接角色不受支持", nil)
		}
	}
	switch r.TLSMode {
	case "", core.TLSDisable, core.TLSPrefer, core.TLSRequire, core.TLSVerifyFull:
	default:
		return core.NewError(core.ErrInvalid, "assets.validate", "TLS 模式不受支持", nil)
	}
	return nil
}

// Save 新建或更新资产并原子落盘。新建时分配 ID 与时间戳；
// 更新时保留创建时间。名称与其他资产冲突（大小写不敏感）时拒绝。
// 失败时不改动磁盘上的旧快照，内存回滚到最近一次成功写入的状态。
func (s *Store) Save(r Record) error {
	if err := Validate(r); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	existing, exists := s.records[r.ID]
	if exists {
		r.CreatedAt = existing.CreatedAt
	} else {
		if r.ID == "" {
			r.ID = core.NewAssetID()
		}
		if _, taken := s.records[r.ID]; taken {
			return core.NewError(core.ErrState, "assets.save", "资产 ID 已被占用", nil)
		}
		r.CreatedAt = now
	}
	if r.CredentialRef == "" && supportedDrivers[r.Driver] {
		return core.NewError(core.ErrInvalid, "assets.save", "连接缺少凭据引用", nil)
	}
	r.UpdatedAt = now
	for id, other := range s.records {
		if id != r.ID && strings.EqualFold(other.Name, r.Name) {
			return core.NewError(core.ErrInvalid, "assets.save",
				fmt.Sprintf("连接名称 %q 已存在", r.Name), nil)
		}
	}
	next := cloneMap(s.records)
	next[r.ID] = r
	if err := s.writeAll(next); err != nil {
		// 写入失败：磁盘与内存都保持旧快照。
		s.records = cloneMap(s.persisted)
		return err
	}
	s.records = next
	return nil
}

// Delete 删除资产并原子落盘。
func (s *Store) Delete(id core.AssetID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.records[id]; !ok {
		return core.NewError(core.ErrNotFound, "assets.delete", "连接不存在", nil)
	}
	next := cloneMap(s.records)
	delete(next, id)
	if err := s.writeAll(next); err != nil {
		s.records = cloneMap(s.persisted)
		return err
	}
	s.records = next
	return nil
}

// Reload 从磁盘重新加载（重启恢复语义）；失败时内存保持不变。
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.records = make(map[core.AssetID]Record)
		return nil
	}
	if err != nil {
		return core.NewError(core.ErrStorage, "assets.reload", "无法读取连接资产文件", err)
	}
	records, err := parse(data)
	if err != nil {
		return err
	}
	fresh := make(map[core.AssetID]Record, len(records))
	for _, r := range records {
		fresh[r.ID] = r
	}
	s.records = fresh
	return nil
}

// writeAll 以临时文件 + 原子重命名持久化全部记录。
// 调用方必须已持有 s.mu。
func (s *Store) writeAll(records map[core.AssetID]Record) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return core.NewError(core.ErrStorage, "assets.write", "无法创建资产目录", err)
	}
	list := make([]Record, 0, len(records))
	for _, r := range records {
		list = append(list, r)
	}
	data, err := json.MarshalIndent(envelope{Version: currentVersion, Assets: list}, "", "  ")
	if err != nil {
		return core.NewError(core.ErrStorage, "assets.write", "资产序列化失败", err)
	}
	temp, err := os.CreateTemp(dir, ".assets-*")
	if err != nil {
		return core.NewError(core.ErrStorage, "assets.write", "无法创建临时文件", err)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		cleanup()
		return core.NewError(core.ErrStorage, "assets.write", "资产写入失败", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "assets.write", "资产写入失败", err)
	}
	if err := s.replaceFile(tempName, s.path); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "assets.write", "资产保存失败，旧配置未改动", err)
	}
	s.persisted = cloneMap(records)
	return nil
}

func cloneMap(src map[core.AssetID]Record) map[core.AssetID]Record {
	dst := make(map[core.AssetID]Record, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
