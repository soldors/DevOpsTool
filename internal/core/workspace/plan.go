package workspace

// G85 · 预检（只读）与计划绑定。
//
// 契约：
//   - Plan 为只读：报告 新增/相同/冲突、需补凭据、需重新信任主机；
//   - 计划与源包摘要、目标配置摘要绑定；应用前任一变化要求重新预检；
//   - 目标文件损坏或版本不受支持时预检拒绝。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/sshcfg"
)

// 目标原生模型的本地别名。
type (
	apicfgCollection  = apicfg.Collection
	apicfgEnvironment = apicfg.Environment
	apicfgRequest     = apicfg.Request
)

// ConflictRule 是同 ID 不同内容条目的处理规则。
type ConflictRule string

const (
	// ConflictSkip：保留目标现状，跳过导入条目（默认，最保守）。
	ConflictSkip ConflictRule = "skip"
	// ConflictReplace：用包内内容替换目标条目。
	ConflictReplace ConflictRule = "replace"
	// ConflictKeepCopy：目标条目不动，包内条目以新 ID 作为副本导入，
	// 并重映射集合/请求等内部引用。
	ConflictKeepCopy ConflictRule = "keep-copy"
)

// planTargetFiles 是计划绑定的目标文件集合。
var planTargetFiles = []string{AssetsFile, APIFile, TrustFile}

// CredentialRefLister 是目标凭据存储的最小探针（避免依赖 credentials 包）。
type CredentialRefLister interface {
	ListRefs() []string
}

// TrustProbe 是目标信任存储的最小探针。
type TrustProbe interface {
	Trusted(hostPort string) bool
}

// StoreTrustProbe 用目标 sshcfg.Store 构建探针。
func StoreTrustProbe(store *sshcfg.Store) TrustProbe {
	if store == nil {
		return nil
	}
	hosts := map[string]bool{}
	for _, rec := range store.List() {
		hosts[rec.Host] = true
	}
	return trustProbeFunc(func(hostPort string) bool { return hosts[hostPort] })
}

type trustProbeFunc func(string) bool

func (f trustProbeFunc) Trusted(hostPort string) bool { return f(hostPort) }

// StoreRefLister 用目标 credentials 元数据构建引用探针。
type refListerFunc func() []string

func (f refListerFunc) ListRefs() []string { return f() }

// RefListerFromEntries 由凭据条目引用列表构建探针（供 UI 适配）。
func RefListerFromEntries(refs []string) CredentialRefLister {
	return refListerFunc(func() []string { return refs })
}

// Plan 是一次只读预检的结果（应用时必须复核绑定）。
type Plan struct {
	PackageDigest   string            `json:"packageDigest"`
	TargetDigests   map[string]string `json:"targetDigests"` // 目标文件 → SHA256（缺失为 absent）
	Items           []PlanItem        `json:"items"`
	NeedsCredential []string          `json:"needsCredential,omitempty"` // 目标凭据存储缺失的引用
	NeedsTrust      []string          `json:"needsTrust,omitempty"`      // 目标未信任的源主机（host:port）
	GeneratedAt     time.Time         `json:"generatedAt"`
	EmptyTarget     bool              `json:"emptyTarget"`
	// PendingRecovery 表示目标存在未完成导入的恢复材料（G90）：
	// 只读提示；Apply 在持锁后独立确认并拒绝，需先 RecoverPending。
	PendingRecovery bool `json:"pendingRecovery,omitempty"`
}

// PlanItem 描述一个条目的处置。
type PlanItem struct {
	Section string `json:"section"` // assets / collections / environments / requests
	ID      string `json:"id"`
	Name    string `json:"name"`
	Action  string `json:"action"` // add / identical / conflict
	Detail  string `json:"detail,omitempty"`
}

// BuildPlan 对目标工作区做只读预检。creds/trust 可为 nil（无法判定时
// 全部列为需补/需重信任）。
func BuildPlan(pkg *Package, targetDir string, creds CredentialRefLister, trust TrustProbe) (*Plan, error) {
	if err := VerifyTargetStores(targetDir); err != nil {
		return nil, err
	}
	plan := &Plan{
		PackageDigest:   pkg.Manifest.PackageDigest,
		TargetDigests:   map[string]string{},
		GeneratedAt:     time.Now().UTC().Truncate(time.Second),
		PendingRecovery: pendingRecoveryLocked(targetDir), // 只读探测；Apply 持锁后独立确认
	}
	for _, name := range planTargetFiles {
		plan.TargetDigests[name] = fileDigest(filepath.Join(targetDir, name))
	}

	assetStore, err := assets.Open(filepath.Join(targetDir, AssetsFile))
	if err != nil {
		return nil, err
	}
	assetsList := assetStore.List()
	colls, envs, reqs, err := readAPIRecords(targetDir)
	if err != nil {
		return nil, err
	}

	targetAssets := map[string]assets.Record{}
	for _, r := range assetsList {
		targetAssets[string(r.ID)] = r
	}
	targetColls := map[string]apicfgCollection{}
	targetEnvs := map[string]apicfgEnvironment{}
	targetReqs := map[string]apicfgRequest{}
	for _, c := range colls {
		targetColls[c.ID] = c
	}
	for _, e := range envs {
		targetEnvs[e.ID] = e
	}
	for _, r := range reqs {
		targetReqs[r.ID] = r
	}
	plan.EmptyTarget = len(targetAssets)+len(targetColls)+len(targetEnvs)+len(targetReqs) == 0

	nameCollides := func(name string, collide map[string]bool) bool {
		return collide[strings.ToLower(name)]
	}
	assetNames := map[string]bool{}
	for _, r := range assetsList {
		assetNames[strings.ToLower(r.Name)] = true
	}
	collNames := map[string]bool{}
	for _, c := range colls {
		collNames[strings.ToLower(c.Name)] = true
	}
	envNames := map[string]bool{}
	for _, e := range envs {
		envNames[strings.ToLower(e.Name)] = true
	}
	reqNamesByColl := map[string]map[string]bool{}
	for _, r := range reqs {
		m := reqNamesByColl[r.CollectionID]
		if m == nil {
			m = map[string]bool{}
			reqNamesByColl[r.CollectionID] = m
		}
		m[strings.ToLower(r.Name)] = true
	}

	for _, a := range pkg.Assets {
		existing, ok := targetAssets[string(a.ID)]
		switch {
		case !ok:
			if nameCollides(a.Name, assetNames) {
				plan.append("assets", string(a.ID), a.Name, "conflict", "目标已有同名连接（ID 不同）")
			} else {
				plan.append("assets", string(a.ID), a.Name, "add", "")
			}
		case identicalAsset(existing, a):
			plan.append("assets", string(a.ID), a.Name, "identical", "")
		default:
			plan.append("assets", string(a.ID), a.Name, "conflict", "目标已有同 ID 且内容不同的连接")
		}
	}
	for _, c := range pkg.Collections {
		existing, ok := targetColls[c.ID]
		switch {
		case !ok:
			if nameCollides(c.Name, collNames) {
				plan.append("collections", c.ID, c.Name, "conflict", "目标已有同名集合（ID 不同）")
			} else {
				plan.append("collections", c.ID, c.Name, "add", "")
			}
		case existing.Name == c.Name:
			plan.append("collections", c.ID, c.Name, "identical", "")
		default:
			plan.append("collections", c.ID, c.Name, "conflict", "目标已有同 ID 且名称不同的集合")
		}
	}
	for _, e := range pkg.Environments {
		existing, ok := targetEnvs[e.ID]
		switch {
		case !ok:
			if nameCollides(e.Name, envNames) {
				plan.append("environments", e.ID, e.Name, "conflict", "目标已有同名环境（ID 不同）")
			} else {
				plan.append("environments", e.ID, e.Name, "add", "")
			}
		case identicalEnv(existing, e):
			plan.append("environments", e.ID, e.Name, "identical", "")
		default:
			plan.append("environments", e.ID, e.Name, "conflict", "目标已有同 ID 且结构不同的环境")
		}
	}
	for _, r := range pkg.Requests {
		existing, ok := targetReqs[r.ID]
		switch {
		case !ok:
			if nameCollides(r.Name, reqNamesByColl[r.CollectionID]) {
				plan.append("requests", r.ID, r.Name, "conflict", "目标同集合已有同名请求（ID 不同）")
			} else {
				plan.append("requests", r.ID, r.Name, "add", "")
			}
		case identicalRequest(existing, r):
			plan.append("requests", r.ID, r.Name, "identical", "")
		default:
			plan.append("requests", r.ID, r.Name, "conflict", "目标已有同 ID 且内容不同的请求")
		}
	}

	// 需补凭据：包内引用在目标凭据存储中不存在（或无法判定）。
	refs := collectCredentialRefs(pkg)
	if creds == nil {
		plan.NeedsCredential = refs
	} else {
		have := map[string]bool{}
		for _, ref := range creds.ListRefs() {
			have[ref] = true
		}
		for _, ref := range refs {
			if !have[ref] {
				plan.NeedsCredential = append(plan.NeedsCredential, ref)
			}
		}
	}
	// 需重新信任：包内主机不在目标信任列表（或无法判定）。
	if trust == nil {
		plan.NeedsTrust = append([]string(nil), pkg.PendingTrustHosts...)
	} else {
		for _, h := range pkg.PendingTrustHosts {
			if !trust.Trusted(h) {
				plan.NeedsTrust = append(plan.NeedsTrust, h)
			}
		}
	}
	sort.Strings(plan.NeedsCredential)
	sort.Strings(plan.NeedsTrust)
	return plan, nil
}

func (p *Plan) append(section, id, name, action, detail string) {
	p.Items = append(p.Items, PlanItem{Section: section, ID: id, Name: name, Action: action, Detail: detail})
}

// collectCredentialRefs 汇总包内全部凭据引用。
func collectCredentialRefs(pkg *Package) []string {
	seen := map[string]bool{}
	var out []string
	add := func(ref string) {
		if ref != "" && !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	for _, a := range pkg.Assets {
		add(string(a.CredentialRef))
	}
	for _, r := range pkg.Requests {
		add(string(r.CredentialRef))
	}
	for _, e := range pkg.Environments {
		for _, v := range e.Variables {
			add(string(v.CredentialRef))
		}
	}
	sort.Strings(out)
	return out
}

// VerifyTargetStores 校验目标工作区现有文件（损坏/版本不受支持拒绝）。
func VerifyTargetStores(dir string) error {
	if _, err := readAssetRecords(dir); err != nil {
		return core.NewError(core.ErrStorage, "workspace.verify", "目标资产文件预检失败", err)
	}
	if _, _, _, err := readAPIRecords(dir); err != nil {
		return core.NewError(core.ErrStorage, "workspace.verify", "目标 API 配置文件预检失败", err)
	}
	if _, err := readTrustHosts(dir); err != nil {
		return core.NewError(core.ErrStorage, "workspace.verify", "目标主机信任文件预检失败", err)
	}
	return nil
}

func fileDigest(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "absent"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// identicalAsset / identicalEnv / identicalRequest 把目标原生记录投影到
// 白名单形态后比较（凭据引用参与比较；占位值恒空）。
func identicalAsset(existing assets.Record, entry AssetEntry) bool {
	return existing.Name == entry.Name && existing.Environment == entry.Environment &&
		existing.Driver == entry.Driver && existing.Host == entry.Host &&
		existing.Port == entry.Port && existing.Database == entry.Database &&
		existing.TLSMode == entry.TLSMode && existing.CredentialRef == entry.CredentialRef &&
		existing.ReadOnly == entry.ReadOnly
}

func identicalEnv(existing apicfgEnvironment, entry EnvironmentEntry) bool {
	if existing.Name != entry.Name || len(existing.Variables) != len(entry.Variables) {
		return false
	}
	for i, v := range entry.Variables {
		// 目标侧受保护变量的值恒为空，包内也恒为空——只比较结构与引用。
		if existing.Variables[i].Key != v.Key || existing.Variables[i].Secret != v.Secret ||
			existing.Variables[i].CredentialRef != v.CredentialRef {
			return false
		}
	}
	return true
}

func identicalRequest(existing apicfgRequest, entry RequestEntry) bool {
	return existing.CollectionID == entry.CollectionID && existing.Name == entry.Name &&
		string(existing.Method) == entry.Method && existing.URL == entry.URL &&
		existing.TimeoutSec == entry.TimeoutSec && string(existing.AuthStyle) == entry.AuthStyle
}
