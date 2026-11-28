package workspace

// G85 · 应用阶段：内存组装 → 暂存 → 日志 → 原子替换 → 提交。
//
// 契约：
//   - 应用前复核计划绑定（包摘要 + 目标文件摘要），任一变化要求重新预检；
//   - 单写者：目标工作区同一时刻只允许一个导入（锁文件，陈旧自动接管）；
//   - 组装全程在内存进行（不触发逐条落盘），全部新内容写入暂存目录后，
//     按日志逐文件原子替换；未完成导入由 RecoverPending 回滚或前滚，
//     保证下一次正常打开只看到完整旧配置或完整新配置；
//   - 默认保留目标无关配置；冲突按显式规则处理，保留副本时重映射
//     集合/请求引用并生成唯一副本名；重复导入同一包不堆积。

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
)

// journalName / lockName 是导入日志与单写者锁的文件名（工作区根下）。
const (
	journalName    = "workspace-import.journal"
	lockName       = "workspace-import.lock"
	stagePrefix    = ".wspstage-"
	backupSuffix   = ".wspbak"
	lockStaleAfter = 15 * time.Minute
)

// ApplyStage 标识应用过程中的检查点（测试故障注入用）。
type ApplyStage string

const (
	StageStaged  ApplyStage = "staged"  // 暂存与日志已写完，尚未替换任何文件
	StageRenamed ApplyStage = "renamed" // 全部文件已替换，尚未写提交状态
)

// ApplyOptions 控制应用行为；FaultInject 仅测试使用（返回错误即中止）。
type ApplyOptions struct {
	Rule        ConflictRule
	FaultInject func(ApplyStage) error
}

// ApplyReport 是应用结果摘要。
type ApplyReport struct {
	Added           int               `json:"added"`
	Identical       int               `json:"identical"`
	Skipped         int               `json:"skipped"`
	Replaced        int               `json:"replaced"`
	Copied          int               `json:"copied"`
	Remapped        map[string]string `json:"remapped,omitempty"` // 保留副本的 ID 重映射
	Files           []string          `json:"files"`
	NeedsCredential []string          `json:"needsCredential,omitempty"`
	NeedsTrust      []string          `json:"needsTrust,omitempty"`
}

// importJournal 是导入日志（磁盘形态）。
type importJournal struct {
	Version       int           `json:"version"`
	State         string        `json:"state"` // staged / committed
	StageDir      string        `json:"stageDir"`
	StartedAt     time.Time     `json:"startedAt"`
	Files         []journalFile `json:"files"`
	PackageDigest string        `json:"packageDigest"`
}

type journalFile struct {
	Name        string `json:"name"` // assets.json / api.json / ssh_trust.json
	StagedPath  string `json:"stagedPath"`
	TargetPath  string `json:"targetPath"`
	BackupPath  string `json:"backupPath,omitempty"`
	HadOriginal bool   `json:"hadOriginal"`
	Skip        bool   `json:"skip,omitempty"` // 无需变更（如双方均无信任文件）
}

// Apply 按 plan 将配置包应用到目标工作区。
// 要求离线维护或单写者前提：应用期间持锁，检测到进行中的导入即拒绝。
func Apply(pkg *Package, plan *Plan, targetDir string, opts ApplyOptions) (*ApplyReport, error) {
	if pkg == nil || plan == nil {
		return nil, core.NewError(core.ErrInvalid, "workspace.apply", "缺少配置包或预检计划", nil)
	}
	if pkg.Manifest.PackageDigest != plan.PackageDigest {
		return nil, rePlanErr("源配置包")
	}
	for _, name := range planTargetFiles {
		if fileDigest(filepath.Join(targetDir, name)) != plan.TargetDigests[name] {
			return nil, rePlanErr("目标工作区")
		}
	}
	lock, err := acquireImportLock(targetDir)
	if err != nil {
		return nil, err
	}
	defer lock.release()

	if opts.Rule == "" {
		opts.Rule = ConflictSkip
	}
	switch opts.Rule {
	case ConflictSkip, ConflictReplace, ConflictKeepCopy:
	default:
		return nil, core.NewError(core.ErrInvalid, "workspace.apply", "冲突规则不受支持", nil)
	}

	bySection := map[string]map[string]PlanItem{}
	for _, item := range plan.Items {
		m := bySection[item.Section]
		if m == nil {
			m = map[string]PlanItem{}
			bySection[item.Section] = m
		}
		m[item.ID] = item
	}

	// ---- 内存组装：目标现状 + 包条目（不触发逐条落盘）----
	assetList, err := readAssetRecords(targetDir)
	if err != nil {
		return nil, err
	}
	colls, envs, reqs, err := readAPIRecords(targetDir)
	if err != nil {
		return nil, err
	}
	outAssets := map[string]assets.Record{}
	for _, r := range assetList {
		outAssets[string(r.ID)] = r
	}
	outColls := map[string]apicfg.Collection{}
	outEnvs := map[string]apicfg.Environment{}
	outReqs := map[string]apicfg.Request{}
	for _, c := range colls {
		outColls[c.ID] = c
	}
	for _, e := range envs {
		outEnvs[e.ID] = e
	}
	for _, r := range reqs {
		outReqs[r.ID] = r
	}

	report := &ApplyReport{}
	remap := map[string]string{}     // 保留副本：旧 ID → 新 ID
	collRemap := map[string]string{} // 集合副本重映射（请求归属修正）

	// 集合（请求归属依赖其重映射，先处理）。
	for _, c := range pkg.Collections {
		item := bySection["collections"][c.ID]
		coll := apicfg.Collection{ID: c.ID, Name: c.Name, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
		switch item.Action {
		case "add":
			outColls[c.ID] = coll
			report.Added++
		case "identical":
			report.Identical++
		case "conflict":
			switch opts.Rule {
			case ConflictSkip:
				report.Skipped++
			case ConflictReplace:
				outColls[c.ID] = coll
				report.Replaced++
			case ConflictKeepCopy:
				taken := map[string]bool{}
				for _, ex := range outColls {
					taken[strings.ToLower(ex.Name)] = true // 副本必须避开原名
				}
				clone := coll
				clone.ID = core.NewID("coll")
				clone.Name = uniqueSuffix(c.Name, taken)
				outColls[clone.ID] = clone
				remap[c.ID] = clone.ID
				collRemap[c.ID] = clone.ID
				report.Copied++
			}
		}
	}

	// 环境（明文值占位 → PendingValue 待补；键与结构保留）。
	for _, e := range pkg.Environments {
		item := bySection["environments"][e.ID]
		env := apicfg.Environment{ID: e.ID, Name: e.Name, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
		for _, v := range e.Variables {
			env.Variables = append(env.Variables, apicfg.Variable{
				Key: v.Key, Secret: v.Secret, CredentialRef: v.CredentialRef,
				PendingValue: !v.Secret, // G85：包内明文值恒为空 → 导入为待补
			})
		}
		switch item.Action {
		case "add":
			outEnvs[e.ID] = env
			report.Added++
		case "identical":
			report.Identical++
		case "conflict":
			switch opts.Rule {
			case ConflictSkip:
				report.Skipped++
			case ConflictReplace:
				outEnvs[e.ID] = env
				report.Replaced++
			case ConflictKeepCopy:
				taken := map[string]bool{}
				for _, ex := range outEnvs {
					taken[strings.ToLower(ex.Name)] = true // 副本必须避开原名
				}
				clone := env
				clone.ID = core.NewID("env")
				clone.Name = uniqueSuffix(e.Name, taken)
				outEnvs[clone.ID] = clone
				remap[e.ID] = clone.ID
				report.Copied++
			}
		}
	}

	// 请求（集合引用按副本重映射修正）。
	for _, r := range pkg.Requests {
		item := bySection["requests"][r.ID]
		req := apicfg.Request{
			ID: r.ID, CollectionID: r.CollectionID, Name: r.Name,
			Method: apicfg.RequestMethod(r.Method), URL: r.URL,
			Headers:       headersFrom(r.Headers),
			TimeoutSec:    r.TimeoutSec,
			CredentialRef: r.CredentialRef, AuthStyle: apicfg.AuthStyle(r.AuthStyle),
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		if newID, copied := collRemap[r.CollectionID]; copied {
			req.CollectionID = newID
		}
		switch item.Action {
		case "add":
			outReqs[r.ID] = req
			report.Added++
		case "identical":
			report.Identical++
		case "conflict":
			switch opts.Rule {
			case ConflictSkip:
				report.Skipped++
			case ConflictReplace:
				outReqs[r.ID] = req
				report.Replaced++
			case ConflictKeepCopy:
				taken := map[string]bool{}
				for _, ex := range outReqs {
					if ex.CollectionID == req.CollectionID {
						taken[strings.ToLower(ex.Name)] = true // 副本必须避开原名
					}
				}
				clone := req
				clone.ID = core.NewID("reqcfg")
				clone.Name = uniqueSuffix(r.Name, taken)
				outReqs[clone.ID] = clone
				remap[r.ID] = clone.ID
				report.Copied++
			}
		}
	}

	// 资产（凭据引用保留为待补）。
	for _, a := range pkg.Assets {
		item := bySection["assets"][string(a.ID)]
		rec := assets.Record{
			ID: a.ID, Name: a.Name, Environment: a.Environment, Driver: a.Driver,
			Host: a.Host, Port: a.Port, Database: a.Database, TLSMode: a.TLSMode,
			CredentialRef: a.CredentialRef, ReadOnly: a.ReadOnly,
			CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		switch item.Action {
		case "add":
			outAssets[string(a.ID)] = rec
			report.Added++
		case "identical":
			report.Identical++
		case "conflict":
			switch opts.Rule {
			case ConflictSkip:
				report.Skipped++
			case ConflictReplace:
				outAssets[string(a.ID)] = rec
				report.Replaced++
			case ConflictKeepCopy:
				taken := map[string]bool{}
				for _, ex := range outAssets {
					taken[strings.ToLower(ex.Name)] = true // 副本必须避开原名
				}
				clone := rec
				clone.ID = core.NewAssetID()
				clone.Name = uniqueSuffix(a.Name, taken)
				outAssets[string(clone.ID)] = clone
				remap[string(a.ID)] = string(clone.ID)
				report.Copied++
			}
		}
	}
	if len(remap) == 0 {
		report.Remapped = nil
	} else {
		report.Remapped = remap
	}

	// ---- 暂存与原子提交 ----
	stageDir, err := os.MkdirTemp(targetDir, stagePrefix)
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法创建暂存目录", err)
	}
	journal := importJournal{
		Version: 1, State: "staged", StageDir: stageDir,
		StartedAt: time.Now().UTC(), PackageDigest: pkg.Manifest.PackageDigest,
	}
	var files []journalFile
	for _, name := range planTargetFiles {
		staged := filepath.Join(stageDir, name)
		stagedOK, err := stageFile(staged, name, targetDir, outAssets, outColls, outEnvs, outReqs)
		if err != nil {
			os.RemoveAll(stageDir)
			return nil, err
		}
		jf := journalFile{Name: name, StagedPath: staged, TargetPath: filepath.Join(targetDir, name)}
		if !stagedOK {
			jf.Skip = true // 双方均无此文件（如信任文件），无需变更
		}
		if !jf.Skip {
			if _, statErr := os.Stat(jf.TargetPath); statErr == nil {
				jf.HadOriginal = true
				jf.BackupPath = jf.TargetPath + backupSuffix
			}
		}
		files = append(files, jf)
	}
	journal.Files = files
	journalBytes, _ := json.MarshalIndent(journal, "", "  ")
	journalPath := filepath.Join(targetDir, journalName)
	if err := os.WriteFile(journalPath, journalBytes, 0o600); err != nil {
		os.RemoveAll(stageDir)
		return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法写入导入日志", err)
	}
	if opts.FaultInject != nil {
		if err := opts.FaultInject(StageStaged); err != nil {
			os.RemoveAll(stageDir)
			os.Remove(journalPath)
			return nil, err
		}
	}
	// 逐文件：备份旧内容 → 原子替换（Skip 项无变更）。
	for _, jf := range files {
		if jf.Skip {
			continue
		}
		if jf.HadOriginal {
			if err := copyFile(jf.TargetPath, jf.BackupPath); err != nil {
				os.RemoveAll(stageDir)
				os.Remove(journalPath)
				return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法备份目标文件", err)
			}
		}
		if err := os.Rename(jf.StagedPath, jf.TargetPath); err != nil {
			// 替换中途失败：回滚已替换文件，保持完整旧配置。
			rollbackFiles(files, journalPath)
			os.RemoveAll(stageDir)
			return nil, core.NewError(core.ErrStorage, "workspace.apply", "目标文件替换失败，已恢复旧配置", err)
		}
	}
	if opts.FaultInject != nil {
		if err := opts.FaultInject(StageRenamed); err != nil {
			rollbackFiles(files, journalPath)
			os.RemoveAll(stageDir)
			return nil, err
		}
	}
	// 提交点：写 committed 状态（此后恢复走前滚），清理备份与日志。
	journal.State = "committed"
	journalBytes, _ = json.MarshalIndent(journal, "", "  ")
	_ = os.WriteFile(journalPath, journalBytes, 0o600) // 失败不影响已替换文件（前滚兜底）
	for _, jf := range files {
		if jf.BackupPath != "" {
			os.Remove(jf.BackupPath)
		}
	}
	os.RemoveAll(stageDir)
	os.Remove(journalPath)

	report.Files = planTargetFiles
	report.NeedsCredential = plan.NeedsCredential
	report.NeedsTrust = plan.NeedsTrust
	return report, nil
}

// headersFrom 转换请求头（值占位）。
func headersFrom(list []RequestHeader) []apicfg.Header {
	out := make([]apicfg.Header, 0, len(list))
	for _, h := range list {
		out = append(out, apicfg.Header{Key: h.Key, Value: h.Value, Secret: h.Secret})
	}
	return out
}

func rePlanErr(what string) error {
	return core.NewError(core.ErrState, "workspace.apply",
		what+"已变化，预检结果失效，请重新预检", nil)
}

func applyErr(section, id string, err error) error {
	return core.NewError(core.ErrInvalid, "workspace.apply",
		fmt.Sprintf("导入%s %s 失败: %s", section, summarize(id), errMessage(err)), err)
}

func errMessage(err error) string {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Message
	}
	return err.Error()
}

// stageFile 在暂存目录写出指定文件的完整新内容。
// 返回 staged=false 表示无需变更（目标无信任文件且本就不生成）。
func stageFile(dest, name, targetDir string, outAssets map[string]assets.Record,
	outColls map[string]apicfg.Collection, outEnvs map[string]apicfg.Environment, outReqs map[string]apicfg.Request) (bool, error) {

	var data []byte
	var err error
	switch name {
	case AssetsFile:
		data, err = json.MarshalIndent(struct {
			Version int             `json:"version"`
			Assets  []assets.Record `json:"assets"`
		}{Version: 1, Assets: recordsToList(outAssets)}, "", "  ")
	case APIFile:
		data, err = marshalAPI(outColls, outEnvs, outReqs)
	case TrustFile:
		// 信任批准保持本机归属：目标信任文件原样保留。
		src := filepath.Join(targetDir, TrustFile)
		if _, statErr := os.Stat(src); errors.Is(statErr, os.ErrNotExist) {
			return false, nil // 目标无信任文件：不生成，无需替换
		}
		data, err = os.ReadFile(src)
		if err != nil {
			return false, core.NewError(core.ErrStorage, "workspace.apply", "无法读取目标信任文件", err)
		}
	default:
		return false, core.NewError(core.ErrInvalid, "workspace.apply", "未知目标文件", nil)
	}
	if err != nil {
		return false, core.NewError(core.ErrStorage, "workspace.apply", "暂存序列化失败", err)
	}
	if err := os.WriteFile(dest, data, 0o600); err != nil {
		return false, core.NewError(core.ErrStorage, "workspace.apply", "暂存写入失败", err)
	}
	return true, nil
}

func recordsToList(src map[string]assets.Record) []assets.Record {
	out := make([]assets.Record, 0, len(src))
	for _, r := range src {
		out = append(out, r)
	}
	return out
}

func marshalAPI(colls map[string]apicfg.Collection, envs map[string]apicfg.Environment, reqs map[string]apicfg.Request) ([]byte, error) {
	env := struct {
		Version      int                  `json:"version"`
		Collections  []apicfg.Collection  `json:"collections"`
		Environments []apicfg.Environment `json:"environments"`
		Requests     []apicfg.Request     `json:"requests"`
	}{Version: 2}
	for _, c := range colls {
		env.Collections = append(env.Collections, c)
	}
	for _, e := range envs {
		env.Environments = append(env.Environments, e)
	}
	for _, r := range reqs {
		env.Requests = append(env.Requests, r)
	}
	return json.MarshalIndent(env, "", "  ")
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}

// rollbackFiles 按日志回滚已替换文件（完整旧配置）。
func rollbackFiles(files []journalFile, journalPath string) {
	for _, jf := range files {
		if jf.HadOriginal {
			if data, err := os.ReadFile(jf.BackupPath); err == nil {
				_ = os.WriteFile(jf.TargetPath, data, 0o600)
			}
		} else {
			_ = os.Remove(jf.TargetPath)
		}
	}
	_ = os.Remove(journalPath)
}

// ---- 单写者锁 ----

type lockHandle struct {
	path string
}

func (l *lockHandle) release() { os.Remove(l.path) }

// acquireImportLock 获取单写者锁；存在新鲜锁时拒绝，陈旧锁接管。
// 锁与预检摘要复核共同构成单写者防护；离线维护前提见接线文档。
func acquireImportLock(targetDir string) (*lockHandle, error) {
	path := filepath.Join(targetDir, lockName)
	if data, err := os.ReadFile(path); err == nil {
		var info struct {
			StartedAt time.Time `json:"startedAt"`
		}
		fresh := false
		if json.Unmarshal(data, &info) == nil && !info.StartedAt.IsZero() &&
			time.Since(info.StartedAt) < lockStaleAfter {
			fresh = true
		}
		if fresh {
			return nil, core.NewError(core.ErrState, "workspace.apply",
				"已有导入或写者进行中（单写者前提），请稍后重试或确认离线维护", nil)
		}
		os.Remove(path) // 陈旧锁接管
	}
	handle := &lockHandle{path: path}
	payload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": time.Now().UTC()})
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法获取单写者锁", err)
	}
	return handle, nil
}

// uniqueSuffix 生成不冲突的副本名（大小写不敏感，追加"（副本N）"）。
func uniqueSuffix(name string, taken map[string]bool) string {
	if !taken[strings.ToLower(name)] {
		return name
	}
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s（副本%d）", name, i)
		if !taken[strings.ToLower(candidate)] {
			return candidate
		}
	}
}
