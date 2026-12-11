// Package credentials 实现凭据引用的存储、解析与脱敏。
//
// 契约（G03）：
//   - 引用缺失 → ErrNotFound；解密/授权失败 → ErrPermission；输入非法 → ErrInvalid。
//   - 秘密本体只在本包与受保护存储之间流转，禁止进入日志、事件与错误文案。
//   - Windows 基线使用 DPAPI（CryptProtectData，Win7 可用，无 CGO），
//     按当前用户作用域保护，附加应用熵防止跨程序复制解密。
package credentials

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// Kind 描述凭据字段的用途组合；驱动适配器按 Kind 读取所需字段。
type Kind string

const (
	KindPassword Kind = "password" // {"password"}
	KindUserPass Kind = "userpass" // {"username","password"}
	KindAPIKey   Kind = "apikey"   // {"apiKey"}，G16 使用
	// KindSSHKey 是 SSH 私钥认证：{"username","keyPath"} + 可选 {"passphrase"}。
	// 口令与密码同等进入加密凭据存储，绝不写入普通主机配置/日志/审计。
	KindSSHKey Kind = "sshkey"
)

// Entry 是一条凭据的持久化元数据；秘密本体加密存放于 blob。
type Entry struct {
	Ref        core.CredentialRef `json:"ref"`
	Kind       Kind               `json:"kind"`
	FieldNames []string           `json:"fieldNames,omitempty"` // 字段名元数据（G52，不含值）
	UpdatedAt  time.Time          `json:"updatedAt"`
}

// RequiredFields 返回认证风格/凭据类型所需的字段名（G52 冻结）。
// 同时接受凭据类型（password/userpass/apikey）与出站风格（bearer/basic/apikey）。
func RequiredFields(kind Kind) []string {
	switch kind {
	case KindPassword, "bearer":
		return []string{"password"}
	case KindUserPass, "basic":
		return []string{"username", "password"}
	case KindAPIKey: // KindAPIKey == "apikey"，同时覆盖出站风格名
		return []string{"apiKey"}
	case KindSSHKey:
		// 口令可选：仅用户名与私钥路径为必需字段。
		return []string{"username", "keyPath"}
	}
	return nil
}

// MatchFields 校验凭据已保存的字段是否满足所需集合；错误只报字段名。
func MatchFields(kind Kind, available []string) error {
	have := map[string]bool{}
	for _, f := range available {
		have[f] = true
	}
	var missing []string
	for _, need := range RequiredFields(kind) {
		if !have[need] {
			missing = append(missing, need)
		}
	}
	if len(missing) > 0 {
		return core.NewError(core.ErrInvalid, "credentials.match",
			"凭据缺少字段: "+strings.Join(missing, ", "), nil)
	}
	return nil
}

type envelope struct {
	Version int           `json:"version"`
	Entries []storedEntry `json:"entries"`
}

type storedEntry struct {
	Entry
	Blob []byte `json:"blob"` // Protector 加密后的 JSON(map[string]string)
}

// Protector 是受保护存储的加密适配接口。实现必须保证：
// 同一进程与用户作用域下 Unprotect(Protect(x)) == x；
// 跨用户或跨程序解密失败并返回错误，而非返回垃圾数据。
type Protector interface {
	Protect(plain []byte) ([]byte, error)
	Unprotect(blob []byte) ([]byte, error)
}

// Store 是基于一个本地文件的凭据集合，实现 core.CredentialResolver。
type Store struct {
	mu        sync.Mutex
	path      string
	protector Protector
	entries   map[core.CredentialRef]storedEntry
	persisted map[core.CredentialRef]storedEntry
	// replaceFile 供测试注入写失败；生产实现为 os.Rename。
	replaceFile func(from, to string) error
}

// Open 打开或首次创建凭据文件。损坏文件返回 ErrStorage 且不改动原文件。
func Open(path string, p Protector) (*Store, error) {
	if p == nil {
		p = SystemProtector()
	}
	s := &Store{
		path:        path,
		protector:   p,
		entries:     make(map[core.CredentialRef]storedEntry),
		persisted:   make(map[core.CredentialRef]storedEntry),
		replaceFile: renameFile,
	}
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if data == nil {
		return s, nil // 首次打开
	}
	entries, err := parse(data)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		s.entries[e.Ref] = e
	}
	s.persisted = cloneMap(s.entries)
	return s, nil
}

func parse(data []byte) ([]storedEntry, error) {
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, core.NewError(core.ErrStorage, "credentials.parse",
			"凭据文件损坏，无法解析", err)
	}
	if env.Version > 1 {
		return nil, core.NewError(core.ErrStorage, "credentials.parse",
			"凭据文件版本不受支持", nil)
	}
	return env.Entries, nil
}

// Put 加密并保存一组字段；同名引用覆盖更新。fields 的键不允许为空值秘密。
func (s *Store) Put(ref core.CredentialRef, kind Kind, fields map[string]string) error {
	if strings.TrimSpace(string(ref)) == "" {
		return core.NewError(core.ErrInvalid, "credentials.put", "凭据引用不能为空", nil)
	}
	switch kind {
	case KindPassword, KindUserPass, KindAPIKey, KindSSHKey:
	default:
		return core.NewError(core.ErrInvalid, "credentials.put", "凭据类型不受支持", nil)
	}
	if len(fields) == 0 {
		return core.NewError(core.ErrInvalid, "credentials.put", "凭据字段不能为空", nil)
	}
	for _, v := range fields {
		if v == "" {
			return core.NewError(core.ErrInvalid, "credentials.put", "凭据字段值不能为空", nil)
		}
	}
	plain, err := json.Marshal(fields)
	if err != nil {
		return core.NewError(core.ErrStorage, "credentials.put", "凭据序列化失败", err)
	}
	blob, err := s.protector.Protect(plain)
	if err != nil {
		return core.NewError(core.ErrStorage, "credentials.protect",
			"凭据保护失败（系统加密组件不可用）", core.ScrubError(err, fields))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sortStrings(names)
	entry := storedEntry{
		Entry: Entry{Ref: ref, Kind: kind, FieldNames: names,
			UpdatedAt: time.Now().UTC().Truncate(time.Second)},
		Blob: blob,
	}
	next := cloneMap(s.entries)
	next[ref] = entry
	if err := s.writeAll(next); err != nil {
		s.entries = cloneMap(s.persisted)
		return err
	}
	s.entries = next
	return nil
}

// Copy saves an independent reference to the same protected fields.
func (s *Store) Copy(source, target core.CredentialRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[source]
	if !ok {
		return core.NewError(core.ErrNotFound, "credentials.copy", "凭据引用不存在", nil)
	}
	if _, exists := s.entries[target]; exists || strings.TrimSpace(string(target)) == "" {
		return core.NewError(core.ErrInvalid, "credentials.copy", "目标凭据引用无效或已存在", nil)
	}
	entry.Ref = target
	entry.UpdatedAt = time.Now().UTC().Truncate(time.Second)
	entry.Blob = append([]byte(nil), entry.Blob...)
	entry.FieldNames = append([]string(nil), entry.FieldNames...)
	next := cloneMap(s.entries)
	next[target] = entry
	if err := s.writeAll(next); err != nil {
		s.entries = cloneMap(s.persisted)
		return err
	}
	s.entries = next
	return nil
}

// Delete 移除一条凭据。
func (s *Store) Delete(ref core.CredentialRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[ref]; !ok {
		return core.NewError(core.ErrNotFound, "credentials.delete", "凭据引用不存在", nil)
	}
	next := cloneMap(s.entries)
	delete(next, ref)
	if err := s.writeAll(next); err != nil {
		s.entries = cloneMap(s.persisted)
		return err
	}
	s.entries = next
	return nil
}

// List 返回引用与元数据，不含秘密本体。
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e.Entry)
	}
	return out
}

// Resolve 实现 core.CredentialResolver：解密并返回字段集合。
// 每次调用现场解密，不做明文缓存。
func (s *Store) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	if err := ctx.Err(); err != nil {
		return nil, core.NewError(core.ErrCanceled, "credentials.resolve",
			"凭据解析已取消", err)
	}
	if strings.TrimSpace(string(ref)) == "" {
		return nil, core.NewError(core.ErrInvalid, "credentials.resolve", "凭据引用为空", nil)
	}
	s.mu.Lock()
	entry, ok := s.entries[ref]
	blob := append([]byte(nil), entry.Blob...)
	s.mu.Unlock()
	if !ok {
		return nil, core.NewError(core.ErrNotFound, "credentials.resolve",
			"凭据引用不存在，请重新保存连接凭据", nil)
	}
	plain, err := s.protector.Unprotect(blob)
	if err != nil {
		// 授权失败（跨用户/跨程序/系统策略）统一映射为权限错误；文案不含秘密。
		return nil, core.NewError(core.ErrPermission, "credentials.resolve",
			"凭据无法解密，可能由其他用户加密或系统策略变更", core.ScrubError(err))
	}
	var fields map[string]string
	if err := json.Unmarshal(plain, &fields); err != nil {
		return nil, core.NewError(core.ErrPermission, "credentials.resolve",
			"凭据内容损坏，请重新保存", err)
	}
	return core.Secrets(fields), nil
}

// ValidateRef 校验引用存在且字段满足所需认证风格（不解密，G52）。
// 语义：引用缺失 → ErrNotFound；字段不匹配 → ErrInvalid（只报字段名）。
func (s *Store) ValidateRef(ref core.CredentialRef, kind Kind) error {
	s.mu.Lock()
	entry, ok := s.entries[ref]
	s.mu.Unlock()
	if !ok {
		return core.NewError(core.ErrNotFound, "credentials.validate",
			"凭据引用不存在，请重新保存", nil)
	}
	return MatchFields(kind, entry.FieldNames)
}

// Wipe 清空全部凭据（危险操作，仅用于重置本地数据）。
func (s *Store) Wipe() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[core.CredentialRef]storedEntry)
	if err := s.writeAll(next); err != nil {
		s.entries = cloneMap(s.persisted)
		return err
	}
	s.entries = next
	return nil
}

// SetReplaceFileForTest 供测试注入写失败（G48 回归）。
func (s *Store) SetReplaceFileForTest(fn func(from, to string) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replaceFile = fn
}

// sortStrings 升序排序（字段名元数据展示稳定）。
func sortStrings(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// RequiredFieldsFor 按出站认证风格返回必需字段（字符串形式，供 apicfg 使用）。
// "bearer"→password；"basic"→username+password；"apikey"→apiKey。
func RequiredFieldsFor(style string) []string {
	switch style {
	case "bearer":
		return []string{"password"}
	case "basic":
		return []string{"username", "password"}
	case "apikey":
		return []string{"apiKey"}
	}
	return nil
}
