package workspace

// G84 · 从真实工作区文件生成版本化配置快照。
//
// 生成过程只读取 assets.json / api.json / ssh_trust.json 的白名单字段，
// 全程不解密凭据（credentials.json 不读）。损坏文件、重复条目、不受
// 支持的版本、超限文件在生成与预检两侧同样拒绝。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/sshcfg"
)

// SourceFiles 是配置快照读取的工作区文件名（生产入口同名文件）。
const (
	AssetsFile   = "assets.json"
	APIFile      = "api.json"
	TrustFile    = "ssh_trust.json"
	CredFileName = "credentials.json" // 仅作占位说明：本包从不读取
)

// Snapshot 从工作区目录生成配置包（含清单与完整性摘要）。
// 只读；失败时返回分类错误且不写任何文件。
func Snapshot(dir string) (*Package, error) {
	now := time.Now().UTC().Truncate(time.Second)
	pkg := &Package{Version: PackageVersion}
	pending := []PendingItem{}

	// 资产：白名单字段 + 待补凭据引用。
	assetRecords, err := readAssetRecords(dir)
	if err != nil {
		return nil, err
	}
	for _, r := range assetRecords {
		if err := ValidateEntryID(string(r.ID)); err != nil {
			return nil, err
		}
		pkg.Assets = append(pkg.Assets, AssetEntry{
			ID: r.ID, Name: r.Name, Environment: r.Environment,
			Driver: r.Driver, Host: r.Host, Port: r.Port,
			Database: r.Database, TLSMode: r.TLSMode,
			CredentialRef: r.CredentialRef, ReadOnly: r.ReadOnly,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
		if r.CredentialRef != "" {
			pending = pendingAppend(pending, "asset-credential", string(r.ID),
				"连接凭据需在目标工作区重新保存（引用已保留）")
		}
	}

	// API 配置：集合/环境/请求，按白名单与占位规则生成。
	colls, envs, reqs, err := readAPIRecords(dir)
	if err != nil {
		return nil, err
	}
	for _, c := range colls {
		if err := ValidateEntryID(c.ID); err != nil {
			return nil, err
		}
		pkg.Collections = append(pkg.Collections, CollectionEntry{
			ID: c.ID, Name: c.Name, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		})
	}
	for _, e := range envs {
		if err := ValidateEntryID(e.ID); err != nil {
			return nil, err
		}
		entry := EnvironmentEntry{
			ID: e.ID, Name: e.Name, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
			Variables: make([]EnvironmentVar, 0, len(e.Variables)),
		}
		for _, v := range e.Variables {
			ev := EnvironmentVar{Key: v.Key, Secret: v.Secret, CredentialRef: v.CredentialRef}
			if v.Secret {
				// 已迁移的受保护变量：引用保留，凭据本体不迁移。
				entry.Variables = append(entry.Variables, ev)
				if v.CredentialRef != "" {
					pending = pendingAppend(pending, "env-var-credential",
						e.ID+":"+v.Key, "受保护变量引用已保留，需在目标重存凭据")
				}
				continue
			}
			// 明文变量值不入包（可能携带秘密的自由文本）。
			entry.Variables = append(entry.Variables, ev)
			pending = pendingAppend(pending, "env-var-value", e.ID+":"+v.Key,
				"明文变量值已占位，导入后需补齐")
		}
		pkg.Environments = append(pkg.Environments, entry)
	}
	for _, r := range reqs {
		if err := ValidateEntryID(r.ID); err != nil {
			return nil, err
		}
		entry := RequestEntry{
			ID: r.ID, CollectionID: r.CollectionID, Name: r.Name,
			Method: string(r.Method), TimeoutSec: r.TimeoutSec,
			CredentialRef: r.CredentialRef, AuthStyle: string(r.AuthStyle),
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		sanitized, queryDropped, userinfoRemoved := SanitizeURLTemplate(r.URL)
		entry.URL = sanitized
		if userinfoRemoved {
			pending = pendingAppend(pending, "url-userinfo", r.ID, "URL 认证信息已移除")
		}
		if queryDropped {
			pending = pendingAppend(pending, "url-query", r.ID, "URL 查询串已省略（可能携带已解析变量）")
		}
		for _, h := range r.Headers {
			entry.Headers = append(entry.Headers, RequestHeader{Key: h.Key, Secret: h.Secret})
			pending = pendingAppend(pending, "header-value", r.ID+":"+h.Key,
				"请求头值已占位")
		}
		if r.Body != "" {
			pending = pendingAppend(pending, "request-body", r.ID, "请求正文已占位")
		}
		if r.CredentialRef != "" {
			pending = pendingAppend(pending, "request-credential", r.ID,
				"请求凭据需在目标工作区重新保存（引用已保留）")
		}
		pkg.Requests = append(pkg.Requests, entry)
	}

	// 主机信任：只取归一化主机名（host:port），不含算法与指纹。
	hosts, err := readTrustHosts(dir)
	if err != nil {
		return nil, err
	}
	pkg.PendingTrustHosts = hosts
	for _, h := range hosts {
		pending = pendingAppend(pending, "ssh-host-trust", h, "主机信任批准保持本机归属，目标需重新确认")
	}

	pkg.Manifest = Manifest{
		Format:        PackageFormat,
		FormatVersion: PackageVersion,
		GeneratedAt:   now,
		Counts: map[string]int{
			"assets":       len(pkg.Assets),
			"collections":  len(pkg.Collections),
			"environments": len(pkg.Environments),
			"requests":     len(pkg.Requests),
			"trustHosts":   len(pkg.PendingTrustHosts),
			"pending":      len(pending),
		},
		Digests: SectionDigests(pkg),
		Pending: pending,
		Notes:   manifestNotes,
	}
	pkg.Manifest.PackageDigest = PackageDigest(pkg)
	return pkg, nil
}

// WritePackage 把配置包写入 dest（完整序列化后校验摘要，再落盘）。
func WritePackage(pkg *Package, dest string) error {
	if pkg.Version != PackageVersion || pkg.Manifest.Format != PackageFormat {
		return core.NewError(core.ErrInvalid, "workspace.write", "配置包格式不受支持", nil)
	}
	if !strings.HasSuffix(dest, packageExt) {
		return core.NewError(core.ErrInvalid, "workspace.write",
			"配置包文件名必须以 "+packageExt+" 结尾", nil)
	}
	data, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return core.NewError(core.ErrStorage, "workspace.write", "配置包序列化失败", err)
	}
	if int64(len(data)) > maxPackageFile {
		return core.NewError(core.ErrStorage, "workspace.write", "配置包超过大小上限", nil)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return core.NewError(core.ErrStorage, "workspace.write", "无法创建目标目录", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(dest), ".wspkg-*")
	if err != nil {
		return core.NewError(core.ErrStorage, "workspace.write", "无法创建临时文件", err)
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		cleanup()
		return core.NewError(core.ErrStorage, "workspace.write", "配置包写入失败", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "workspace.write", "配置包写入失败", err)
	}
	if err := os.Rename(tempName, dest); err != nil {
		cleanup()
		return core.NewError(core.ErrStorage, "workspace.write", "配置包保存失败", err)
	}
	return nil
}

// LoadPackage 读取并校验配置包文件（预检第一步）。
func LoadPackage(path string) (*Package, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, core.NewError(core.ErrNotFound, "workspace.load", "配置包不存在", err)
	}
	if !info.Mode().IsRegular() {
		return nil, core.NewError(core.ErrInvalid, "workspace.load", "配置包必须是常规文件", nil)
	}
	if info.Size() > maxPackageFile {
		return nil, core.NewError(core.ErrStorage, "workspace.load",
			fmt.Sprintf("配置包超过大小上限（%d 字节）", maxPackageFile), nil)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.load", "无法读取配置包", err)
	}
	var pkg Package
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.load", "配置包损坏，无法解析", err)
	}
	if pkg.Version > PackageVersion {
		return nil, core.NewError(core.ErrStorage, "workspace.load",
			fmt.Sprintf("配置包版本 %d 不受支持，请升级程序", pkg.Version), nil)
	}
	if pkg.Version != PackageVersion || pkg.Manifest.Format != PackageFormat {
		return nil, core.NewError(core.ErrStorage, "workspace.load", "配置包格式不受支持", nil)
	}
	if pkg.Manifest.PackageDigest != PackageDigest(&pkg) {
		return nil, core.NewError(core.ErrStorage, "workspace.load",
			"配置包完整性校验失败（内容与摘要不一致）", nil)
	}
	sections := SectionDigests(&pkg)
	for name, want := range pkg.Manifest.Digests {
		if sections[name] != want {
			return nil, core.NewError(core.ErrStorage, "workspace.load",
				fmt.Sprintf("配置包节 %s 完整性校验失败", name), nil)
		}
	}
	// 条目 ID 安全字符集与重复条目检测。
	seenAsset := map[core.AssetID]bool{}
	for i := range pkg.Assets {
		if err := ValidateEntryID(string(pkg.Assets[i].ID)); err != nil {
			return nil, err
		}
		if seenAsset[pkg.Assets[i].ID] {
			return nil, duplicateErr("资产", string(pkg.Assets[i].ID))
		}
		seenAsset[pkg.Assets[i].ID] = true
	}
	seenColl := map[string]bool{}
	for i := range pkg.Collections {
		if err := ValidateEntryID(pkg.Collections[i].ID); err != nil {
			return nil, err
		}
		if seenColl[pkg.Collections[i].ID] {
			return nil, duplicateErr("集合", pkg.Collections[i].ID)
		}
		seenColl[pkg.Collections[i].ID] = true
	}
	seenEnv := map[string]bool{}
	for i := range pkg.Environments {
		if err := ValidateEntryID(pkg.Environments[i].ID); err != nil {
			return nil, err
		}
		if seenEnv[pkg.Environments[i].ID] {
			return nil, duplicateErr("环境", pkg.Environments[i].ID)
		}
		seenEnv[pkg.Environments[i].ID] = true
	}
	seenReq := map[string]bool{}
	for i := range pkg.Requests {
		if err := ValidateEntryID(pkg.Requests[i].ID); err != nil {
			return nil, err
		}
		if seenReq[pkg.Requests[i].ID] {
			return nil, duplicateErr("请求", pkg.Requests[i].ID)
		}
		seenReq[pkg.Requests[i].ID] = true
	}
	return &pkg, nil
}

func duplicateErr(section, id string) error {
	return core.NewError(core.ErrStorage, "workspace.load",
		fmt.Sprintf("%s存在重复条目: %s", section, summarize(id)), nil)
}

// readAssetRecords 读取并校验 assets.json（版本、损坏、重复条目）。
func readAssetRecords(dir string) ([]assets.Record, error) {
	path := filepath.Join(dir, AssetsFile)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // 首次打开语义：空节
	}
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "无法读取资产文件", err)
	}
	if info.Size() > maxSourceFile {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "资产文件超过大小上限", nil)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "无法读取资产文件", err)
	}
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "资产文件损坏，无法解析", err)
	}
	if probe.Version != nil && *probe.Version > 1 {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot",
			fmt.Sprintf("资产文件版本 %d 不受支持", *probe.Version), nil)
	}
	var env struct {
		Assets []assets.Record `json:"assets"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "资产文件损坏，无法解析", err)
	}
	seen := map[core.AssetID]bool{}
	for _, r := range env.Assets {
		if seen[r.ID] {
			return nil, duplicateErr("资产（源文件）", string(r.ID))
		}
		seen[r.ID] = true
	}
	return env.Assets, nil
}

// readAPIRecords 读取并校验 api.json（版本、损坏、重复条目）。
func readAPIRecords(dir string) ([]apicfg.Collection, []apicfg.Environment, []apicfg.Request, error) {
	path := filepath.Join(dir, APIFile)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, core.NewError(core.ErrStorage, "workspace.snapshot", "无法读取 API 配置文件", err)
	}
	if info.Size() > maxSourceFile {
		return nil, nil, nil, core.NewError(core.ErrStorage, "workspace.snapshot", "API 配置文件超过大小上限", nil)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, core.NewError(core.ErrStorage, "workspace.snapshot", "无法读取 API 配置文件", err)
	}
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, nil, nil, core.NewError(core.ErrStorage, "workspace.snapshot", "API 配置文件损坏，无法解析", err)
	}
	if probe.Version != nil && *probe.Version > 2 {
		return nil, nil, nil, core.NewError(core.ErrStorage, "workspace.snapshot",
			fmt.Sprintf("API 配置文件版本 %d 不受支持", *probe.Version), nil)
	}
	var env struct {
		Collections  []apicfg.Collection  `json:"collections"`
		Environments []apicfg.Environment `json:"environments"`
		Requests     []apicfg.Request     `json:"requests"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, nil, nil, core.NewError(core.ErrStorage, "workspace.snapshot", "API 配置文件损坏，无法解析", err)
	}
	seenColl, seenEnv, seenReq := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range env.Collections {
		if seenColl[c.ID] {
			return nil, nil, nil, duplicateErr("集合（源文件）", c.ID)
		}
		seenColl[c.ID] = true
	}
	for _, e := range env.Environments {
		if seenEnv[e.ID] {
			return nil, nil, nil, duplicateErr("环境（源文件）", e.ID)
		}
		seenEnv[e.ID] = true
	}
	for _, r := range env.Requests {
		if seenReq[r.ID] {
			return nil, nil, nil, duplicateErr("请求（源文件）", r.ID)
		}
		seenReq[r.ID] = true
	}
	return env.Collections, env.Environments, env.Requests, nil
}

// readTrustHosts 读取信任文件中的主机名（不含指纹与算法）。
func readTrustHosts(dir string) ([]string, error) {
	path := filepath.Join(dir, TrustFile)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "无法读取主机信任文件", err)
	}
	if info.Size() > maxSourceFile {
		return nil, core.NewError(core.ErrStorage, "workspace.snapshot", "主机信任文件超过大小上限", nil)
	}
	store, err := sshcfg.Open(path)
	if err != nil {
		return nil, err // 分类错误（损坏/版本不受支持）
	}
	out := make([]string, 0)
	for _, rec := range store.List() {
		out = append(out, rec.Host)
	}
	return out, nil
}

// SanitizeURLTemplate 清除 URL 模板中的认证信息与查询串/片段：
//   - scheme://user:pass@host → scheme://host（模板变量 {{}} 不受影响；密码含 @ 时按 authority 最后一个 @ 剥离）；
//   - 查询串整体省略（可能携带已解析秘密的参数），返回省略标记；#fragment 同样不进入快照。
//
// 返回 (清洗后 URL, 是否省略了查询串, 是否移除了认证信息)。
func SanitizeURLTemplate(raw string) (string, bool, bool) {
	out := raw
	userinfoRemoved := false
	if schemeIdx := strings.Index(out, "://"); schemeIdx > 0 {
		rest := out[schemeIdx+3:]
		authEnd := strings.IndexAny(rest, "/?#")
		if authEnd < 0 {
			authEnd = len(rest)
		}
		auth := rest[:authEnd]
		// 只在 authority 段内找最后一个 @：密码含 @ 时不残留密码后半段，路径里的 @ 不误删。
		if at := strings.LastIndexByte(auth, '@'); at >= 0 {
			out = out[:schemeIdx+3] + auth[at+1:] + rest[authEnd:]
			userinfoRemoved = true
		}
	}
	queryDropped := false
	if qi := strings.Index(out, "?"); qi >= 0 {
		out = out[:qi]
		queryDropped = true
	}
	if hi := strings.Index(out, "#"); hi >= 0 {
		out = out[:hi]
	}
	return out, queryDropped, userinfoRemoved
}
