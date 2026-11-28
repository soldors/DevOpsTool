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
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	journalName  = "workspace-import.journal"
	lockName     = "workspace-import.lock"
	stagePrefix  = ".wspstage-"
	backupSuffix = ".wspbak"
)

// ApplyStage 标识应用过程中的检查点（测试故障注入用）。
type ApplyStage string

const (
	StageStaged     ApplyStage = "staged"     // 暂存与"准备中"日志已写完（G89：尚未开始备份与替换）
	StageBackups    ApplyStage = "backups"    // G89：每份备份就绪并校验后逐个触发
	StageRenamed    ApplyStage = "renamed"    // 全部文件已替换，尚未写提交状态
	StageCommitMark ApplyStage = "commitmark" // G89：提交标记落盘前（注入可模拟标记写入失败）
)

// 日志状态（G89 三态机）：preparing = 备份未齐、保证未替换任何目标；
// ready = 备份齐备且校验、替换可能已开始；committed = 新配置已完整落盘。
const (
	journalStatePreparing = "preparing"
	journalStateReady     = "ready"
	journalStateCommitted = "committed"
	// journalStateStaged 是旧版本日志状态（备份逐个惰性生成）：
	// 恢复按 ready 处理（可重入回滚）。
	journalStateStaged = "staged"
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
	// OriginalSHA256 是替换前目标内容的摘要（G90）：备份缺失时作为
	// "目标已恢复为原始内容"的核验证据；旧格式日志无此字段。
	OriginalSHA256 string `json:"originalSha256,omitempty"`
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

	// G90：写入任何新暂存/备份/日志之前，检查是否存在待恢复事务
	// （上次导入的日志与恢复材料）。发现即拒绝——新导入不得覆盖
	// 上一次导入的恢复材料；恢复完成后必须重新预检并提交。
	if pendingRecoveryLocked(targetDir) {
		return nil, core.NewError(core.ErrState, "workspace.apply",
			"需先恢复上次未完成的导入（调用 RecoverPending 完成恢复后请重新预检）", nil)
	}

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
		Version: 1, State: journalStatePreparing, StageDir: stageDir,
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
	journalPath := filepath.Join(targetDir, journalName)
	if err := writeJournalFile(journalPath, journal); err != nil {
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
	// G89：替换开始前，准备并校验全部备份（任一失败 → 零变更退出，
	// 仅清理本次已确认的暂存/预备材料）。此阶段日志始终为 preparing——
	// 此处中断（含真实进程退出）恢复时保证目标文件未被改动。
	for i := range files {
		jf := &files[i]
		if jf.Skip || !jf.HadOriginal {
			continue
		}
		if err := copyFile(jf.TargetPath, jf.BackupPath); err != nil {
			removePreparedMaterials(files, journalPath, stageDir)
			return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法备份目标文件: "+jf.Name, err)
		}
		if !filesEqual(jf.BackupPath, jf.TargetPath) {
			removePreparedMaterials(files, journalPath, stageDir)
			return nil, core.NewError(core.ErrStorage, "workspace.apply", "备份校验失败: "+jf.Name, nil)
		}
		// G90：记录替换前目标内容摘要——备份缺失时回滚以此核验
		// "目标确已恢复为原始内容"。
		jf.OriginalSHA256 = fileSHA256(jf.TargetPath)
		if opts.FaultInject != nil {
			if err := opts.FaultInject(StageBackups); err != nil {
				removePreparedMaterials(files, journalPath, stageDir)
				return nil, err
			}
		}
	}
	// 全部备份就绪并校验：可靠落盘 ready 状态——此后才允许第一次替换。
	journal.State = journalStateReady
	if err := writeJournalFile(journalPath, journal); err != nil {
		removePreparedMaterials(files, journalPath, stageDir)
		return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法写入备份就绪状态", err)
	}
	// 替换阶段：第一个文件开始替换后，任何失败必须完整回滚；
	// 回滚失败则保留日志与备份（冷启动可恢复）并显式报错。
	for _, jf := range files {
		if jf.Skip {
			continue
		}
		if err := os.Rename(jf.StagedPath, jf.TargetPath); err != nil {
			if rbErr := rollbackAllChecked(files, journalPath); rbErr != nil {
				return nil, core.NewError(core.ErrStorage, "workspace.apply",
					"替换失败且回滚未完全完成，已保留恢复材料（导入日志/备份/暂存），请冷启动恢复", rbErr)
			}
			os.RemoveAll(stageDir)
			return nil, core.NewError(core.ErrStorage, "workspace.apply", "目标文件替换失败，已恢复旧配置", err)
		}
	}
	if opts.FaultInject != nil {
		if err := opts.FaultInject(StageRenamed); err != nil {
			if rbErr := rollbackAllChecked(files, journalPath); rbErr != nil {
				return nil, core.NewError(core.ErrStorage, "workspace.apply",
					"回滚未完全完成，已保留恢复材料（导入日志/备份/暂存），请冷启动恢复", rbErr)
			}
			os.RemoveAll(stageDir)
			return nil, err
		}
		if err := opts.FaultInject(StageCommitMark); err != nil {
			_ = err // 注入破坏提交标记落盘条件（如日志被目录占据）
		}
	}
	// 提交点：写 committed 状态（此后恢复走前滚）。
	journal.State = journalStateCommitted
	if err := writeJournalFile(journalPath, journal); err != nil {
		// G89：提交标记写入失败必须显式返回并保留恢复材料——
		// 冷启动看到 ready 状态会回滚到完整旧配置，随后可重新导入。
		return nil, core.NewError(core.ErrState, "workspace.apply",
			"导入内容已替换，但提交标记写入失败：冷启动将恢复为旧配置，请重新导入", err)
	}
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
	_ = rollbackAllChecked(files, journalPath)
}

// rollbackAllChecked 可重入回滚（G89/G91）：先核验全部必需材料
// （不写任何目标），再执行恢复；全部恢复并校验成功之前不删除日志
// 与备份；重复执行幂等。
//
// 核验规则（G91）：
//   - 备份在场：必须与日志记载的原始摘要一致（损坏备份拒绝，目标
//     不被改动）；
//   - 备份缺失：目标当前摘要与原始摘要一致才视为已恢复；
//   - 无可信原始摘要证据（旧格式日志/仅有备份）：需人工确认或补齐
//     恢复材料——不从待验证的备份自身推断证据；
//   - 任一必要材料核验失败 → "恢复未完成"，保留日志、备份与暂存。
func rollbackAllChecked(files []journalFile, journalPath string) error {
	// 第一遍：核验全部必需材料（零写入）。
	for i := range files {
		jf := &files[i]
		if jf.Skip || !jf.HadOriginal {
			continue
		}
		if _, statErr := os.Stat(jf.BackupPath); errors.Is(statErr, os.ErrNotExist) {
			// 备份缺失：目标当前摘要与原始摘要一致才视为已恢复。
			if err := verifyRestoredWithoutBackup(jf); err != nil {
				return err
			}
			continue
		}
		if jf.OriginalSHA256 == "" {
			return errNeedsManualConfirmation(jf)
		}
		if actual := fileSHA256(jf.BackupPath); actual != jf.OriginalSHA256 {
			return errRecoveryIncomplete(jf, fmt.Errorf("备份内容与记录的原始摘要不符（疑似损坏），目标未被改动"))
		}
	}
	// 第二遍：执行恢复（材料已全部核验）。
	for i := range files {
		jf := &files[i]
		if jf.Skip {
			continue
		}
		if jf.HadOriginal {
			if _, statErr := os.Stat(jf.BackupPath); errors.Is(statErr, os.ErrNotExist) {
				continue // 已恢复（核验通过），无需复制
			}
			if err := copyFile(jf.BackupPath, jf.TargetPath); err != nil {
				return err
			}
			if !filesEqual(jf.BackupPath, jf.TargetPath) {
				return core.NewError(core.ErrStorage, "workspace.rollback",
					"回滚校验失败: "+jf.Name, nil)
			}
		} else {
			if err := os.Remove(jf.TargetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	// 全部恢复并校验成功：清理备份材料与日志。
	for _, jf := range files {
		if jf.BackupPath != "" {
			os.Remove(jf.BackupPath)
		}
	}
	os.Remove(journalPath)
	return nil
}

// errNeedsManualConfirmation 是缺少可信原始摘要证据时的明确状态
// （G91）：需人工确认或补齐恢复材料；文件保持原样。
func errNeedsManualConfirmation(jf *journalFile) error {
	return core.NewError(core.ErrStorage, "workspace.rollback",
		fmt.Sprintf("恢复未完成: %s 缺少可信的原始摘要证据，需人工确认或补齐恢复材料，文件已保留", jf.Name), nil)
}

// removePreparedMaterials 清理尚未开始替换时的预备材料（零变更退出）。
// 仅删除本次导入已确认产生的文件（外部障碍残留尽力清理，不报错）。
func removePreparedMaterials(files []journalFile, journalPath, stageDir string) {
	for _, jf := range files {
		if jf.BackupPath != "" {
			os.Remove(jf.BackupPath)
		}
	}
	os.Remove(journalPath)
	os.RemoveAll(stageDir)
}

// verifyRestoredWithoutBackup 在备份缺失时核验目标已恢复为原始内容
// （G91）：唯一可信证据是日志记载的原始摘要——目标当前内容与之
// 一致才视为已恢复。目标与暂存内容不同只说明两者不同，不构成恢复
// 证据；缺少摘要证据时需人工确认或补齐恢复材料。
func verifyRestoredWithoutBackup(jf *journalFile) error {
	if jf.OriginalSHA256 == "" {
		return errNeedsManualConfirmation(jf)
	}
	if _, err := os.ReadFile(jf.TargetPath); err != nil {
		return errRecoveryIncomplete(jf, err)
	}
	if fileSHA256(jf.TargetPath) == jf.OriginalSHA256 {
		return nil // 目标确已恢复为原始内容
	}
	return errRecoveryIncomplete(jf, fmt.Errorf("目标仍为未提交内容（与原始摘要不符）"))
}

func errRecoveryIncomplete(jf *journalFile, cause error) error {
	return core.NewError(core.ErrStorage, "workspace.rollback",
		fmt.Sprintf("恢复未完成: %s 的备份缺失且无法核验已恢复为原始内容，已保留全部恢复材料", jf.Name), cause)
}

// fileSHA256 计算文件内容 SHA256（hex）。
func fileSHA256(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// pendingRecoveryLocked 报告目标工作区是否存在待恢复事务或遗留恢复
// 材料（调用方必须已持有排他锁，G91）：导入日志、遗留备份文件或孤儿
// 暂存目录任一在位即视为待处理——新导入不得覆盖或清理它们。
func pendingRecoveryLocked(targetDir string) bool {
	if _, err := os.Stat(filepath.Join(targetDir, journalName)); err == nil {
		return true
	}
	for _, name := range planTargetFiles {
		if _, err := os.Stat(filepath.Join(targetDir, name+backupSuffix)); err == nil {
			return true // 遗留备份（旧导入的材料，即使日志已缺失）
		}
	}
	if entries, err := os.ReadDir(targetDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), stagePrefix) {
				return true // 孤儿暂存目录
			}
		}
	}
	return false
}

// writeJournalFile 原子写入导入日志（临时文件 + 重命名）。
func writeJournalFile(path string, journal importJournal) error {
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".wspjournal-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		cleanup()
		return err
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// filesEqual 报告两文件内容是否逐字节一致（备份校验用）。
func filesEqual(a, b string) bool {
	da, err := os.ReadFile(a)
	if err != nil {
		return false
	}
	db, err := os.ReadFile(b)
	if err != nil {
		return false
	}
	return bytes.Equal(da, db)
}

// nowUTC 返回当前 UTC 时间（锁诊断信息用）。
func nowUTC() time.Time { return time.Now().UTC() }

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
