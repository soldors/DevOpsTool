// Package workspace 实现 OpsTool 工作区配置的备份、跨设备迁移与恢复。
//
// 契约（G84）：
//   - 配置包是单一 JSON 文件（*.opsworkspace.json），字段白名单生成；
//   - 凭据值、DPAPI 密文、主机信任指纹等秘密本体一律不进入配置包；
//     保留类型与待补凭据引用，迁移后经现有凭据/信任流程重绑；
//   - 当前会话、响应正文、审计历史、旧快照不读取、不迁移（本机归属）；
//   - 预检只读；应用前包与目标配置的摘要必须与预检一致；
//   - 恢复到既有工作区默认保留无关配置，同 ID 不同内容按显式规则处理。
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"opstool/internal/core"
)

// PackageFormat / PackageVersion 是配置包格式标识与当前版本。
const (
	PackageFormat    = "opstool-workspace"
	PackageVersion   = 1
	manifestSection  = "manifest"
	maxSourceFile    = int64(32 << 20) // 单个源文件上限（32MiB）
	maxPackageFile   = int64(64 << 20) // 配置包上限（64MiB）
	packageExt       = ".opsworkspace.json"
)

// Package 是可移植的工作区配置包（版本 1）。
type Package struct {
	Version           int               `json:"version"`
	Manifest          Manifest          `json:"manifest"`
	Assets            []AssetEntry      `json:"assets"`
	Collections       []CollectionEntry `json:"collections"`
	Environments      []EnvironmentEntry `json:"environments"`
	Requests          []RequestEntry    `json:"requests"`
	PendingTrustHosts []string          `json:"pendingTrustHosts,omitempty"` // 需重新信任的源主机（host:port，不含指纹）
}

// Manifest 是清单与完整性摘要；Pending 列出迁移后需人工补齐的字段。
type Manifest struct {
	Format        string            `json:"format"`
	FormatVersion int               `json:"formatVersion"`
	GeneratedAt   time.Time         `json:"generatedAt"`
	Counts        map[string]int    `json:"counts"`
	Digests       map[string]string `json:"digests"`       // 节 → SHA256(canonical JSON)
	PackageDigest string            `json:"packageDigest"` // 除本字段外全包 canonical JSON 的 SHA256
	Pending       []PendingItem     `json:"pending"`
	Notes         []string          `json:"notes"`
}

// PendingItem 描述一个迁移后需补齐/重绑的字段。
type PendingItem struct {
	Kind   string `json:"kind"`   // asset-credential / request-credential / env-var-value / env-var-credential / url-query / url-userinfo / header-value / request-body / ssh-host-trust
	Ref    string `json:"ref"`    // 定位（如 asset ID、reqcfg ID、envID:key）
	Detail string `json:"detail"` // 已脱敏的人类可读说明
}

// AssetEntry 是资产的迁移形态（凭据只保留引用）。
type AssetEntry struct {
	ID            core.AssetID       `json:"id"`
	Name          string             `json:"name"`
	Environment   core.Environment   `json:"environment"`
	Driver        core.Driver        `json:"driver"`
	Host          string             `json:"host"`
	Port          int                `json:"port"`
	Database      string             `json:"database"`
	TLSMode       string             `json:"tlsMode,omitempty"`
	CredentialRef core.CredentialRef `json:"credentialRef,omitempty"` // 待补凭据引用
	ReadOnly      bool               `json:"readOnly"`
	CreatedAt     time.Time          `json:"createdAt"`
	UpdatedAt     time.Time          `json:"updatedAt"`
}

// CollectionEntry 是集合的迁移形态（字段全集）。
type CollectionEntry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// EnvironmentEntry 是环境的迁移形态：明文变量值一律占位，受保护变量
// 只保留键与凭据引用。
type EnvironmentEntry struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Variables []EnvironmentVar   `json:"variables"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedAt time.Time          `json:"updatedAt"`
}

// EnvironmentVar 是环境变量的迁移形态。
type EnvironmentVar struct {
	Key           string             `json:"key"`
	Secret        bool               `json:"secret,omitempty"`
	CredentialRef core.CredentialRef `json:"credentialRef,omitempty"` // 受保护变量的待补引用
	// Value 恒为空：明文值不入包，导入后由用户经界面补齐。
	Value string `json:"value,omitempty"`
}

// RequestEntry 是请求的迁移形态：URL 去认证信息与查询串、头值与正文
// 全部占位；方法/归属/认证风格与凭据引用保留。
type RequestEntry struct {
	ID            string             `json:"id"`
	CollectionID  string             `json:"collectionId"`
	Name          string             `json:"name"`
	Method        apicfgMethod       `json:"method"`
	URL           string             `json:"url"` // 已清除认证信息与查询串
	Headers       []RequestHeader    `json:"headers"`
	Body          string             `json:"body"` // 恒为空
	TimeoutSec    int                `json:"timeoutSec"`
	CredentialRef core.CredentialRef `json:"credentialRef,omitempty"` // 待补凭据引用
	AuthStyle     apicfgAuthStyle    `json:"authStyle,omitempty"`
	CreatedAt     time.Time          `json:"createdAt"`
	UpdatedAt     time.Time          `json:"updatedAt"`
}

// RequestHeader 保留键与秘密标记，值占位。
type RequestHeader struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"` // 恒为空
	Secret bool   `json:"secret,omitempty"`
}

// apicfgMethod / apicfgAuthStyle 是 apicfg 模型字符串的本地镜像
// （避免向 apicfg 包要求导出额外别名）。
type apicfgMethod = string
type apicfgAuthStyle = string

// SectionDigests 计算各节内容的 SHA256（canonical JSON）。
func SectionDigests(p *Package) map[string]string {
	out := map[string]string{}
	digest := func(name string, v any) {
		data, err := json.Marshal(v)
		if err != nil {
			out[name] = "unmarshalable"
			return
		}
		sum := sha256.Sum256(data)
		out[name] = hex.EncodeToString(sum[:])
	}
	digest("assets", p.Assets)
	digest("collections", p.Collections)
	digest("environments", p.Environments)
	digest("requests", p.Requests)
	digest("pendingTrustHosts", p.PendingTrustHosts)
	return out
}

// PackageDigest 计算整包摘要：对除 Manifest.PackageDigest 之外的
// 全包 canonical JSON 做 SHA256。写入与校验两侧共用。
func PackageDigest(p *Package) string {
	clone := *p
	clone.Manifest.PackageDigest = ""
	data, err := json.Marshal(&clone)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// PackageFileName 返回包的建议文件名（含时间戳，不含本地路径信息）。
func PackageFileName(at time.Time) string {
	return "workspace-" + at.UTC().Format("20060102-150405") + packageExt
}

// ValidateEntryID 校验条目 ID 的安全字符集（导入侧防异常路径）。
func ValidateEntryID(id string) error {
	if id == "" || len(id) > 128 {
		return core.NewError(core.ErrInvalid, "workspace.id", "条目 ID 非法", nil)
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return core.NewError(core.ErrInvalid, "workspace.id",
				fmt.Sprintf("条目 ID 含非法字符: %q", summarize(id)), nil)
		}
	}
	return nil
}

func summarize(s string) string {
	if len(s) > 32 {
		return s[:32] + "…"
	}
	return s
}

// pendingAppend 追加一个待补项（去重）。
func pendingAppend(list []PendingItem, kind, ref, detail string) []PendingItem {
	for _, p := range list {
		if p.Kind == kind && p.Ref == ref && p.Detail == detail {
			return list
		}
	}
	return append(list, PendingItem{Kind: kind, Ref: ref, Detail: detail})
}

// manifestNotes 是固定的脱敏与迁移边界说明。
var manifestNotes = []string{
	"凭据值、DPAPI 密文与私钥不进入配置包；仅保留凭据引用，导入后经凭据流程重绑",
	"明文环境变量值、请求头值、请求正文一律占位；URL 去除认证信息与查询串",
	"SSH 主机信任批准保持本机归属；包内仅列主机名（host:port），不含指纹",
	"当前会话、响应正文、审计历史与本机旧快照不迁移",
}
