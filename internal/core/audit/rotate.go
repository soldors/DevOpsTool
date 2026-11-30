package audit

// G102 · 可重入的轮转事务与恢复。
//
// 契约：
//   - 轮转 = 预写日志（WAL）保护的多步文件事务：计划先落盘（.rotate
//     日志），每步执行成功后推进进度；任何一步失败都精确回滚已产生
//     效果的步骤（逐项检查结果），全部回滚完成后才清理日志；
//   - 中断恢复（冷重开）：日志存在 → 按日志恢复。提交点（.pending→.1）
//     之前中断 → 回滚（记录零丢失，材料全部还原）；提交点之后中断 →
//     只完成原定保留策略（补删 .retiring），不重跑轮转；
//   - 恢复可重入：回滚基于文件实况（效果检测）而非进度计数，中断于
//     任何一步的改名前后都能被下一次打开正确续作或补齐；
//   - 恢复失败（如撤销移位被真实共享锁阻止）→ 返回 ErrStorage 分类
//     错误，保留全部恢复材料；后续追加与新轮转被拒绝，不覆盖材料；
//   - 旧版（无日志）.pending/.retiring 现场：仅当布局可被唯一解释时
//     恢复（未移位 / 单洞级联移位 / 提交后清理）；证据不足 → 保留现
//     场并明确报错，绝不猜测文件归属；
//   - 代次在轮转开始时递增（全程持锁）：快照查询经互斥锁同步的代次
//     复核要么看到轮转前完整布局，要么得到可识别的失效错误。

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"opstool/internal/core"
)

// 轮转日志文件名后缀（与 .pending/.retiring 同目录）。
const (
	rotateJournalSuffix    = ".rotate"
	rotateJournalTmpSuffix = ".rotate.tmp"
	rotateJournalVersion   = 1
)

// 轮转日志阶段：active=事务进行中；aborted=已完全回滚（仅剩补删日志）。
const (
	rotatePhaseActive  = "active"
	rotatePhaseAborted = "aborted"
)

// 轮转步骤类型。
const (
	rotateStepMove   = "move"
	rotateStepDelete = "delete"
)

// rotateStep 是轮转计划中的一步。
type rotateStep struct {
	Kind string `json:"kind"` // move / delete
	From string `json:"from"`
	To   string `json:"to,omitempty"` // delete 步骤为空
}

// rotateJournal 是轮转预写日志：完整计划 + 已完成步骤数（进度仅在
// 每步成功后推进；中断至多使进度落后一步，恢复按文件实况校正）。
// G103：回滚阶段同样持久化——RollbackDone 是从 Done 起已确认处理完
// 成（撤销或确认无效果）的步骤数，回滚按指针 Done-RollbackDone 续作；
// 冷重开据此区分"尚未执行 / 已执行但进度未落盘（≤一步，按文件实况
// 校正）/ 已确认完成"，不再用正向 Done 或源/目标并存单独推断回滚状态。
type rotateJournal struct {
	Version     int          `json:"v"`
	Phase       string       `json:"phase"`
	Steps       []rotateStep `json:"steps"`
	Done        int          `json:"done"`
	RollbackDone int         `json:"rollbackDone,omitempty"` // G103：回滚已确认进度
}

func (s *Store) rotateJournalPath() string     { return s.path + rotateJournalSuffix }
func (s *Store) rotateJournalTmpPath() string  { return s.path + rotateJournalTmpSuffix }
func (s *Store) rotatePendingPath() string     { return s.path + ".pending" }
func (s *Store) rotateRetiringPath() string    { return s.path + ".retiring" }
func (s *Store) rotateCommitStep() rotateStep  { return rotateStep{Kind: rotateStepMove, From: s.rotatePendingPath(), To: s.archiveName(1)} }

// writeRotateJournal 原子更新轮转日志（临时文件 + 落盘 + 原子替换）。
// 日志写入不经过 replaceFile 测试钩子——钩子只针对业务重命名。
func (s *Store) writeRotateJournal(j *rotateJournal) error {
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	tmp := s.rotateJournalTmpPath()
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, s.rotateJournalPath())
}

// fileExists 报告路径是否存在（读取错误按不存在处理并返回错误）。
func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// recoveryEntryPresent 报告恢复路径条目本身是否存在（G109：os.Lstat
// 不跟随链接——悬空的 .pending/.retiring 联接/符号链接条目同样算残
// 留，不能因链接目标缺失而漏判）；核验出错按存在处理（保守，保留现
// 场）。
func recoveryEntryPresent(p string) bool {
	_, err := os.Lstat(p)
	return err == nil || !errors.Is(err, os.ErrNotExist)
}

// rotatePlanLocked 计算轮转步骤序列（源存在性在计划时验证）：
// 当前文件→.pending；最老归档→.retiring（延迟清理）；归档从高到低
// 逐位后移；.pending→.1（提交点）；删除 .retiring（原定保留策略）。
func (s *Store) rotatePlanLocked() ([]rotateStep, error) {
	var steps []rotateStep
	steps = append(steps, rotateStep{Kind: rotateStepMove, From: s.path, To: s.rotatePendingPath()})
	oldestExists := false
	if s.maxArchives >= 1 {
		oldest := s.archiveName(s.maxArchives)
		has, err := fileExists(oldest)
		if err != nil {
			return nil, core.NewError(core.ErrStorage, "audit.rotate", "无法读取最老归档信息", err)
		}
		if has {
			oldestExists = true
			steps = append(steps, rotateStep{Kind: rotateStepMove, From: oldest, To: s.rotateRetiringPath()})
		}
	}
	for n := s.maxArchives - 1; n >= 1; n-- {
		from := s.archiveName(n)
		has, err := fileExists(from)
		if err != nil {
			return nil, core.NewError(core.ErrStorage, "audit.rotate", "无法读取归档信息", err)
		}
		if has {
			steps = append(steps, rotateStep{Kind: rotateStepMove, From: from, To: s.archiveName(n + 1)})
		}
	}
	steps = append(steps, s.rotateCommitStep())
	// 原定保留策略：.retiring 由上面"最老归档"步骤创建（计划时它尚不
	// 存在，不能按当前存在性判定），其删除属于计划的一部分。
	if oldestExists {
		steps = append(steps, rotateStep{Kind: rotateStepDelete, From: s.rotateRetiringPath()})
	}
	return steps, nil
}

// execMoveStepForward 幂等执行移动步骤：源存在 → 改名（检查结果）；
// 源已消失且目标存在 → 中断于改名后，幂等跳过；其余组合均为证据冲突。
func (s *Store) execMoveStepForward(step rotateStep) error {
	fromHas, err := fileExists(step.From)
	if err != nil {
		return err
	}
	toHas, err := fileExists(step.To)
	if err != nil {
		return err
	}
	switch {
	case fromHas && toHas:
		return fmt.Errorf("目标已存在且源未消失（证据冲突）: %s -> %s", step.From, step.To)
	case fromHas:
		return s.replaceFile(step.From, step.To)
	case toHas:
		return nil
	default:
		return fmt.Errorf("源与目标均不存在（证据冲突）: %s -> %s", step.From, step.To)
	}
}

// execDeleteStep 幂等执行删除步骤（原定保留策略）。
func (s *Store) execDeleteStep(step rotateStep) error {
	has, err := fileExists(step.From)
	if err != nil {
		return err
	}
	if !has {
		return nil
	}
	return os.Remove(step.From)
}

// executeRotateSteps 从指定进度开始执行剩余步骤；每步成功后推进进度
// 并落盘日志。任何一步失败立即中止（日志与现场保留，可重入恢复）。
func (s *Store) executeRotateSteps(j *rotateJournal, from int) error {
	for i := from; i < len(j.Steps); i++ {
		step := j.Steps[i]
		var err error
		if step.Kind == rotateStepDelete {
			err = s.execDeleteStep(step)
		} else {
			err = s.execMoveStepForward(step)
		}
		if err != nil {
			return fmt.Errorf("轮转步骤 %d (%s -> %s) 失败: %w", i, step.From, step.To, err)
		}
		j.Done = i + 1
		if wErr := s.writeRotateJournal(j); wErr != nil {
			return fmt.Errorf("轮转步骤 %d 后写入日志失败: %w", i, wErr)
		}
	}
	return nil
}

// rollbackJournalLocked 精确回滚：按计划逆序撤销已产生效果的移动步骤。
// 进度语义：Done = 已确认完成的正向步骤数（中断至多使其落后实际一步
// ——改名成功但进度推进丢失）；RollbackDone = 回滚已确认处理的步骤数
// （G103：每步处理后立即落盘，指针 = Done-RollbackDone）。指针之前的
// 索引已确认处理（撤销或确认无效果），不可重扫；指针及之后的索引按
// 文件实况判定——正向改名成功但进度未落盘的步骤会被正确撤销，已完成
// 撤销但进度未落盘的步骤会被正确跳过。每步检查结果；失败立即中止并
// 保留日志与现场（可重入恢复）。
func (s *Store) rollbackJournalLocked(j *rotateJournal) error {
	commit := s.rotateCommitStep()
	for i := j.Done - j.RollbackDone; i >= 0; i-- {
		if i >= len(j.Steps) {
			// 指针越界（日志由旧版本写入且 Done 超出计划）→ 证据冲突。
			return fmt.Errorf("回滚证据冲突（进度 %d 超出计划长度 %d）", j.Done, len(j.Steps))
		}
		advance := func() error {
			j.RollbackDone++
			return s.writeRotateJournal(j)
		}
		step := j.Steps[i]
		if step.Kind != rotateStepMove || step.From == commit.From {
			// 删除步骤在提交前无效果；提交步骤由调用方按阶段分流。
			if err := advance(); err != nil {
				return err
			}
			continue
		}
		fromHas, err := fileExists(step.From)
		if err != nil {
			return err
		}
		toHas, err := fileExists(step.To)
		if err != nil {
			return err
		}
		switch {
		case toHas && fromHas:
			return fmt.Errorf("回滚证据冲突（源与目标并存）: %s -> %s", step.From, step.To)
		case toHas:
			// 正向效果存在（中断于改名后，进度尚未落盘）→ 撤销。
			if err := s.replaceFile(step.To, step.From); err != nil {
				return fmt.Errorf("撤销移位失败: %s -> %s: %w", step.To, step.From, err)
			}
		case fromHas:
			// 正向未执行（或撤销已完成但进度未落盘）→ 无效果。
		default:
			return fmt.Errorf("回滚证据冲突（源与目标均缺失）: %s -> %s", step.From, step.To)
		}
		if err := advance(); err != nil {
			return err
		}
	}
	return nil
}

// archiveIndexOf 从路径提取数字归档代数（path.<n>）；非本 Store 的
// 数字归档路径返回 false。
func archiveIndexOf(p, root string) (int, bool) {
	if root == "" || !strings.HasPrefix(p, root+".") {
		return 0, false
	}
	suffix := p[len(root)+1:]
	if !isAllDigits(suffix) {
		return 0, false
	}
	n, err := strconv.Atoi(suffix)
	if err != nil {
		return 0, false
	}
	return n, true
}

func isAllDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ownsRotatePath 报告路径是否属于本 Store 的合法轮转路径集合
// （G105：WAL 步骤归属校验）。
func (s *Store) ownsRotatePath(p string) bool {
	if p == s.path || p == s.rotatePendingPath() || p == s.rotateRetiringPath() {
		return true
	}
	_, ok := archiveIndexOf(p, s.path)
	return ok
}

// validateRotateJournal 在执行任何恢复动作（写入、改名、删除、创建
// 活动文件）之前完整校验 WAL（G105）：版本、阶段、正向/回滚进度范围、
// 提交点唯一性、步骤归属与顺序（符合当前 Store 的合法轮转路径）、
// 进度与文件布局的相容性。缺少可信证据返回 ErrStorage——保留日志与
// 全部恢复材料，不创建活动文件。
func (s *Store) validateRotateJournal(j *rotateJournal) error {
	bad := func(reason string) error {
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转日志证据无效（"+reason+"），已保留日志与全部恢复材料，请人工核对后处理", nil)
	}
	if j.Version != rotateJournalVersion {
		return bad("版本不符")
	}
	switch j.Phase {
	case rotatePhaseActive, rotatePhaseAborted:
	default:
		return bad("阶段未知")
	}
	if j.Done < 0 || j.Done > len(j.Steps) {
		return bad(fmt.Sprintf("正向进度越界: done=%d steps=%d", j.Done, len(j.Steps)))
	}
	// 回滚进度：指针 = Done-RollbackDone ∈ [-1, Done]（-1 = 全部槽位
	// 已处理、日志即将标记 aborted 的合法瞬态）。
	if j.RollbackDone < 0 || j.RollbackDone > j.Done+1 {
		return bad(fmt.Sprintf("回滚进度越界: rollbackDone=%d done=%d", j.RollbackDone, j.Done))
	}
	if len(j.Steps) < 2 {
		return bad("步骤过少")
	}
	// 步骤归属与顺序：合法形态 = [活动文件→.pending] [, .N→.retiring]
	// [, 归档从高到低移位…] , [.pending→.1（提交，唯一）] [, delete .retiring]。
	commit := s.rotateCommitStep()
	commitIdx := -1
	prevShiftN := -1
	sawRetiring := false
	for i, st := range j.Steps {
		switch st.Kind {
		case rotateStepMove:
			if !s.ownsRotatePath(st.From) || (st.To != "" && !s.ownsRotatePath(st.To)) {
				return bad(fmt.Sprintf("步骤 %d 归属错误: %s -> %s", i, st.From, st.To))
			}
		case rotateStepDelete:
			if st.From != s.rotateRetiringPath() {
				return bad(fmt.Sprintf("步骤 %d 删除对象错误: %s", i, st.From))
			}
		default:
			return bad(fmt.Sprintf("步骤 %d 类型未知: %s", i, st.Kind))
		}
		if i == 0 {
			if st.Kind != rotateStepMove || st.From != s.path || st.To != s.rotatePendingPath() {
				return bad("首步必须是活动文件暂存")
			}
			continue
		}
		isCommit := st.Kind == rotateStepMove && st.From == commit.From && st.To == commit.To
		if isCommit {
			if commitIdx >= 0 {
				return bad("提交步骤重复")
			}
			commitIdx = i
			continue
		}
		if commitIdx >= 0 {
			// 提交之后仅允许一个 delete .retiring 收尾。
			if i != len(j.Steps)-1 || st.Kind != rotateStepDelete {
				return bad(fmt.Sprintf("提交步骤（索引 %d）之后出现非法步骤 %d", commitIdx, i))
			}
			continue
		}
		if st.Kind != rotateStepMove {
			return bad(fmt.Sprintf("提交步骤之前出现删除步骤 %d", i))
		}
		if st.From == s.archiveName(s.maxArchives) && st.To == s.rotateRetiringPath() {
			if sawRetiring || prevShiftN >= 0 {
				return bad("retiring 步骤位置或重复错误")
			}
			sawRetiring = true
			continue
		}
		fromN, ok := archiveIndexOf(st.From, s.path)
		if !ok || st.To != s.archiveName(fromN+1) {
			return bad(fmt.Sprintf("步骤 %d 不是合法移位: %s -> %s", i, st.From, st.To))
		}
		// G106：与计划生成同一降序契约——移位从高代到低代（.2→.3 先于
		// .1→.2），后一步的源代数必须严格小于前一步；重复、逆序、越界
		// 均拒绝。有缺口但由生产计划合法生成的归档布局不受影响。
		if prevShiftN >= 0 && fromN >= prevShiftN {
			return bad(fmt.Sprintf("步骤 %d 移位顺序错误: n=%d", i, fromN))
		}
		if fromN >= s.maxArchives || fromN < 1 {
			return bad(fmt.Sprintf("步骤 %d 移位越界: n=%d", i, fromN))
		}
		prevShiftN = fromN
	}
	if commitIdx < 1 {
		return bad("缺少提交步骤")
	}
	if len(j.Steps)-commitIdx > 2 {
		return bad("提交步骤之后步骤过多")
	}
	// 进度与布局相容（G105）：健全不变量——按正向进度、提交点与回滚
	// 指针推断活动文件/暂存文件的存在性（与移位链回填、进度落后槽位、
	// 回滚中间态均相容）：
	//   Done > 提交点（已提交，前滚清理）→ 两者均不在（活动由追加重建）
	//   Done == 提交点（提交改名可能已执行/未执行，回滚步 0 可能已撤
	//     销/未撤销）→ 四种组合均合法，不做布局约束
	//   Done < 提交点 且 指针 ≤ 0（未开始或已完全回滚的瞬态）→ 恰存在其一
	//   Done < 提交点 且 指针 > 0（提交前、回滚未达步 0）→ 暂存在、活动不在
	// 回滚完成态的日志通常已被删除；仅剩未标记 aborted 的瞬态日志时
	// 按相应分支接受，由恢复流程补删。
	if j.Phase == rotatePhaseActive {
		currentHas, err := fileExists(s.path)
		if err != nil {
			return err
		}
		pendingHas, err := fileExists(s.rotatePendingPath())
		if err != nil {
			return err
		}
		pointer := j.Done - j.RollbackDone
		switch {
		case j.Done > commitIdx:
			if pendingHas || currentHas {
				return bad("进度与布局矛盾: 提交后要求暂存文件与活动文件均不在")
			}
		case j.Done == commitIdx:
			// 提交点：提交改名与回滚步 0 的执行状态均不确定，无强约束。
		case pointer <= 0:
			if currentHas == pendingHas {
				return bad("进度与布局矛盾: 活动文件与暂存文件应恰存在其一")
			}
		default:
			if currentHas || !pendingHas {
				return bad("进度与布局矛盾: 提交前要求暂存文件在且活动文件不在")
			}
		}
	}
	return nil
}

// verifyAbortedRollbackLayout 核验 aborted 日志的回滚证据（G106）：
// 回滚进度一致（新日志要求回滚已全部处理；缺少回滚进度的旧日志按现
// 场证据判定），且布局已还原——活动文件在、.pending 与 .retiring 不在
// （无与完成状态矛盾的残留材料）。证据矛盾或不足返回 ErrStorage，
// 保留 WAL、暂存与归档。
func (s *Store) verifyAbortedRollbackLayout(j *rotateJournal) error {
	bad := func(reason string) error {
		return core.NewError(core.ErrStorage, "audit.rotate",
			"已中止轮转的回滚证据不一致（"+reason+"），已保留日志与全部恢复材料，请人工核对后处理", nil)
	}
	// 回滚进度一致性：新日志（带回滚进度）的回滚必须已全部处理
	// （RollbackDone == Done+1）；旧日志（无回滚进度，RollbackDone=0）
	// 仅按现场证据判定。
	if j.RollbackDone != 0 && j.RollbackDone != j.Done+1 {
		return bad(fmt.Sprintf("回滚进度矛盾: rollbackDone=%d done=%d", j.RollbackDone, j.Done))
	}
	// G108：活动文件与计划要求归位的归档必须是该路径上的普通文件——
	// 缺失、目录、链接或无法核验均不能证明原文件已还原（fileExists
	// 会把目录/链接当"存在"，此处按类型严格核验）。
	checkRegular := func(p, label string) error {
		fi, err := os.Lstat(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return bad(label + "缺失")
			}
			return bad(label + "无法核验: " + err.Error())
		}
		switch {
		case fi.IsDir():
			return bad(label + "是目录而非普通文件")
		case fi.Mode()&os.ModeSymlink != 0:
			return bad(label + "是链接而非普通文件")
		case !fi.Mode().IsRegular():
			return bad(label + "不是普通文件")
		}
		return nil
	}
	if err := checkRegular(s.path, "活动文件"); err != nil {
		return err
	}
	// 布局证据：暂存与最老归档恢复材料已还原（按条目本身判定——
	// G109：悬空的联接/符号链接条目同样是残留，无论链接目标是否存在）。
	if recoveryEntryPresent(s.rotatePendingPath()) {
		return bad("暂存文件残留（含悬空恢复条目）")
	}
	if recoveryEntryPresent(s.rotateRetiringPath()) {
		return bad("最老归档恢复材料残留（含悬空恢复条目）")
	}
	// G107：确认计划能证明原先存在的归档已还原——移位源与移入
	// .retiring 的最老归档。正常保留链允许有缺口（仅要求计划能证明
	// 的归档）；缺失、目录、链接或无法核验即回滚未完成，保留 WAL 与
	// 现存数据原样。
	for _, p := range s.plannedArchiveSources(j) {
		if err := checkRegular(p, "计划内原有归档 "+filepath.Base(p)); err != nil {
			return err
		}
	}
	return nil
}

// plannedArchiveSources 从已验证的轮转计划推导轮转开始前存在的归档
// （各移位步骤的源与移入 .retiring 的最老归档——G107）。
func (s *Store) plannedArchiveSources(j *rotateJournal) []string {
	commit := s.rotateCommitStep()
	var out []string
	seen := map[string]bool{}
	for i, st := range j.Steps {
		if i == 0 || st.Kind != rotateStepMove || st.From == commit.From {
			continue
		}
		if _, ok := archiveIndexOf(st.From, s.path); ok && !seen[st.From] {
			seen[st.From] = true
			out = append(out, st.From)
		}
	}
	return out
}

// recoverRotationLocked 打开存储时完成被打断的轮转（可重入、幂等）。
func (s *Store) recoverRotationLocked() error {
	// G110：恢复材料按路径条目本身判定在场，并在任何读取/清理/改名
	// 之前核验类型——悬空联接、链接、目录或无法核验 → ErrStorage，
	// 保留日志与现场，不创建新活动文件。
	for _, p := range []string{s.rotateJournalPath(), s.rotatePendingPath(), s.rotateRetiringPath()} {
		if err := s.verifyRecoveryMaterial(p); err != nil {
			return err
		}
	}
	// 残留的日志临时文件不是恢复材料（决策只读正式日志）；尽力清理。
	if err := os.Remove(s.rotateJournalTmpPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = err // 清理失败不影响恢复正确性
	}
	data, err := os.ReadFile(s.rotateJournalPath())
	if err == nil {
		return s.recoverFromJournal(data)
	}
	if errors.Is(err, os.ErrNotExist) {
		// 无日志 → 旧版 .pending/.retiring 布局推断（材料类型已在入口
		// 核验；悬空条目在此之前已被拒绝，不会落入本分支）。
		return s.recoverLegacyRotationLocked()
	}
	// G110：日志条目已核验为普通文件——读取失败是证据问题而非缺失，
	// 保留现场（不再把悬空条目的读取失败当"日志缺失"落入旧版推断）。
	return core.NewError(core.ErrStorage, "audit.rotate", "无法读取轮转日志，已保留现场", err)
}

// verifyRecoveryMaterial 核验单个恢复材料条目：在场（按条目本身）且为
// 普通文件（G110）；缺失返回 nil（合法），悬空联接/链接/目录/无法核验
// 返回 ErrStorage。
func (s *Store) verifyRecoveryMaterial(p string) error {
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return core.NewError(core.ErrStorage, "audit.rotate",
			"恢复材料无法核验（"+filepath.Base(p)+"），已保留现场", err)
	}
	if !fi.Mode().IsRegular() {
		kind := "非普通文件"
		switch {
		case fi.IsDir():
			kind = "目录"
		case fi.Mode()&os.ModeSymlink != 0:
			kind = "链接（含悬空联接）"
		}
		return core.NewError(core.ErrStorage, "audit.rotate",
			"恢复材料不是普通文件（"+filepath.Base(p)+": "+kind+"），已保留现场，请人工核对后处理", nil)
	}
	return nil
}

// recoverFromJournal 按预写日志恢复：提交前中断 → 精确回滚；提交后
// 中断 → 只完成原定保留策略；已回滚标记 → 仅补删日志。
func (s *Store) recoverFromJournal(data []byte) error {
	var j rotateJournal
	if err := json.Unmarshal(data, &j); err != nil || j.Version != rotateJournalVersion {
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转日志无法解析（证据不足），已保留现场，请人工排查后再清理", err)
	}
	// G105：执行任何恢复动作之前完整校验 WAL——证据无效时保留日志与
	// 全部恢复材料，不创建活动文件。
	if err := s.validateRotateJournal(&j); err != nil {
		return err
	}
	switch j.Phase {
	case rotatePhaseAborted:
		// G106：aborted 只有在回滚证据一致（布局已还原）时才允许清理
		// 日志——否则保留 WAL、暂存与归档，不创建新活动文件。
		if err := s.verifyAbortedRollbackLayout(&j); err != nil {
			return err
		}
		// 已完全回滚：仅补删日志。
		if err := os.Remove(s.rotateJournalPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return core.NewError(core.ErrStorage, "audit.rotate", "无法清理已中止轮转的日志", err)
		}
		return nil
	case rotatePhaseActive:
	default:
		return core.NewError(core.ErrStorage, "audit.rotate", "轮转日志阶段未知（证据不足），已保留现场", nil)
	}
	commitIdx := -1
	commit := s.rotateCommitStep()
	for i, st := range j.Steps {
		if st.Kind == commit.Kind && st.From == commit.From && st.To == commit.To {
			commitIdx = i
			break
		}
	}
	if commitIdx < 0 {
		return core.NewError(core.ErrStorage, "audit.rotate", "轮转日志缺少提交步骤（证据不足），已保留现场", nil)
	}
	// 提交判定：进度越过提交点，或恰在提交点且提交改名的效果已在
	// （进度至多落后一步——提交改名成功但日志推进中断）。
	commitToHas, err := fileExists(commit.To)
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法读取归档信息", err)
	}
	commitFromHas, err := fileExists(commit.From)
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法读取暂存文件信息", err)
	}
	committed := j.Done > commitIdx ||
		(j.Done == commitIdx && commitToHas && !commitFromHas)
	if committed {
		// 已提交：只执行原定保留策略（剩余步骤幂等），不重跑轮转。
		if err := s.executeRotateSteps(&j, j.Done); err != nil {
			return core.NewError(core.ErrStorage, "audit.rotate",
				"完成已提交轮转的保留清理失败，已保留现场", err)
		}
		if err := os.Remove(s.rotateJournalPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return core.NewError(core.ErrStorage, "audit.rotate", "已提交轮转完成但日志清理失败，已保留现场", err)
		}
		return nil
	}
	// 未提交：精确回滚（可重入），完成后才清理日志。
	if err := s.rollbackJournalLocked(&j); err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转恢复（回滚）失败，已保留全部恢复材料，请排除占用后重新打开", err)
	}
	j.Phase = rotatePhaseAborted
	if err := s.writeRotateJournal(&j); err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "轮转已回滚但日志标记失败，已保留现场", err)
	}
	if err := os.Remove(s.rotateJournalPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return core.NewError(core.ErrStorage, "audit.rotate", "轮转已回滚但日志清理失败，已保留现场", err)
	}
	return nil
}

// recoverLegacyRotationLocked 恢复旧版（无日志）.pending/.retiring 现场。
// 仅处理可被唯一解释的布局；证据不足 → 保留现场并明确报错。
func (s *Store) recoverLegacyRotationLocked() error {
	pending := s.rotatePendingPath()
	retiring := s.rotateRetiringPath()
	// G110：材料在场按条目本身判定（悬空条目也算在场；类型已由恢复
	// 入口统一核验为普通文件）。
	pendingHas := recoveryEntryPresent(pending)
	retiringHas := recoveryEntryPresent(retiring)
	if !pendingHas && !retiringHas {
		return nil // 无恢复现场
	}
	if !pendingHas {
		// G104：仅凭 .pending 缺失不能判定轮转已提交——旧版部分回滚
		// （归档撤销失败、活动文件已还原）同样没有 .pending。保留清理
		// 需要提交完成的可信证据：活动文件不存在（提交点后由追加重建）
		// 且归档链 .1..N 完整（提交后各代已移位到位）。证据不足 →
		// 保留全部现场（不删除 .retiring、不创建新活动文件）。
		if retiringHas {
			currentHas, err := fileExists(s.path)
			if err != nil {
				return core.NewError(core.ErrStorage, "audit.rotate", "无法读取历史文件信息", err)
			}
			chainComplete := true
			for n := 1; n <= s.maxArchives; n++ {
				has, err := fileExists(s.archiveName(n))
				if err != nil {
					return core.NewError(core.ErrStorage, "audit.rotate", "无法读取归档信息", err)
				}
				if !has {
					chainComplete = false
					break
				}
			}
			if currentHas || !chainComplete {
				return core.NewError(core.ErrStorage, "audit.rotate",
					"旧版轮转现场证据不足（无法证明轮转已提交，最老归档恢复材料保留），已保留现场，请人工核对后处理", nil)
			}
			if err := os.Remove(retiring); err != nil {
				return core.NewError(core.ErrStorage, "audit.rotate", "清理最老归档失败，已保留现场", err)
			}
		}
		return nil
	}
	// .pending 存在：提交未完成 → 回滚到轮转前布局。
	currentHas, err := fileExists(s.path)
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法读取历史文件信息", err)
	}
	if currentHas {
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转恢复证据不足（活动文件与暂存文件并存），已保留现场", nil)
	}
	exists := make([]bool, s.maxArchives+1)
	var holes []int
	for n := 1; n <= s.maxArchives; n++ {
		has, err := fileExists(s.archiveName(n))
		if err != nil {
			return core.NewError(core.ErrStorage, "audit.rotate", "无法读取归档信息", err)
		}
		exists[n] = has
		if !has {
			holes = append(holes, n)
		}
	}
	// 布局可判定性：
	//   retiring 存在 ⟹ .N 在轮转开始时存在并被移入 .retiring。
	//   移位从高到低执行：已移位部分形如"单洞 + 高位回填"。
	//   可唯一解释的布局 = 未移位（洞仅在 .N 或无洞）或单洞级联；
	//   多洞/零洞（retiring 在场）等组合证据不足。
	undoShifts := func() error {
		for n := 1; n <= s.maxArchives-1; n++ {
			cur := s.archiveName(n)
			next := s.archiveName(n + 1)
			curHas, err := fileExists(cur)
			if err != nil {
				return err
			}
			nextHas, err := fileExists(next)
			if err != nil {
				return err
			}
			if !curHas && nextHas {
				// .n 已移位 → .n+1 的内容移回 .n（级联向上）。
				if err := s.replaceFile(next, cur); err != nil {
					return fmt.Errorf("撤销移位失败: %s -> %s: %w", next, cur, err)
				}
			}
		}
		return nil
	}
	restoreOldest := func() error {
		if !retiringHas {
			return nil
		}
		oldest := s.archiveName(s.maxArchives)
		has, err := fileExists(oldest)
		if err != nil {
			return err
		}
		if has {
			return fmt.Errorf("回滚证据冲突（%s 与 .retiring 并存）", oldest)
		}
		return s.replaceFile(retiring, oldest)
	}
	switch {
	case retiringHas && len(holes) == 1 && holes[0] == s.maxArchives:
		// 未移位：.N 已入 .retiring，其余归档原位。恢复 .N 与活动文件。
		if err := restoreOldest(); err != nil {
			return s.rotationRecoveryError(err)
		}
	case retiringHas && len(holes) == 1:
		// 单洞级联（洞在 .h < .N，.N 已被移位回填）：撤销整条移位链，
		// 链尾 .N 腾出后恢复 .retiring → .N。
		if err := undoShifts(); err != nil {
			return s.rotationRecoveryError(err)
		}
		if err := restoreOldest(); err != nil {
			return s.rotationRecoveryError(err)
		}
	case retiringHas:
		return core.NewError(core.ErrStorage, "audit.rotate",
			"旧版轮转现场证据不足（归档布局无法唯一判定文件归属），已保留现场", nil)
	case len(holes) == 0 || (len(holes) == 1 && holes[0] == s.maxArchives):
		// retiring 不存在：未发生任何移位（提交前中断于暂存/最老归档
		// 缺失场景）→ 仅需还原活动文件。
	default:
		if err := undoShifts(); err != nil {
			return s.rotationRecoveryError(err)
		}
	}
	// 还原活动文件（恢复的最后一步；失败时材料仍在，可重入）。
	if err := s.replaceFile(pending, s.path); err != nil {
		return s.rotationRecoveryError(fmt.Errorf("还原活动文件失败: %s -> %s: %w", pending, s.path, err))
	}
	return nil
}

// rotationRecoveryError 包装恢复失败：保留材料，阻止后续写入覆盖。
func (s *Store) rotationRecoveryError(err error) error {
	return core.NewError(core.ErrStorage, "audit.rotate",
		"轮转恢复（回滚）失败，已保留全部恢复材料，请排除占用后重新打开", err)
}

// recoveryPendingLocked 报告轮转恢复材料是否仍在（恢复未完成——布局
// 处于部分轮转状态）。调用方须持有 s.mu：与轮转互斥，不会观察到轮转
// 中间状态；统计错误按未完成处理（保守）。
func (s *Store) recoveryPendingLocked() bool {
	for _, p := range []string{s.rotateJournalPath(), s.rotatePendingPath(), s.rotateRetiringPath()} {
		// G109：按条目本身判定（Lstat 不跟随链接）——悬空的恢复条目
		// 同样视为恢复未完成，读接口不会漏判。
		if recoveryEntryPresent(p) {
			return true
		}
	}
	return false
}

// errRecoveryPending 是恢复未完成时快照族入口的统一状态错误。
func errRecoveryPending() error {
	return core.NewError(core.ErrState, "audit.snapshot",
		"轮转恢复未完成（存在恢复材料），当前审计布局不完整，暂不能提供快照；请排除占用后重试", nil)
}

// guardRecoveryMaterials 拒绝在恢复材料未清理时开始新轮转。
func (s *Store) guardRecoveryMaterials() error {
	// G109：按条目本身判定（Lstat 不跟随链接）——悬空的恢复条目同样
	// 阻止新轮转覆盖材料。
	if recoveryEntryPresent(s.rotateJournalPath()) {
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转恢复未完成（存在轮转日志），拒绝开始新轮转以保护恢复材料", nil)
	}
	for _, p := range []string{s.rotatePendingPath(), s.rotateRetiringPath()} {
		if recoveryEntryPresent(p) {
			return core.NewError(core.ErrStorage, "audit.rotate",
				"轮转恢复未完成（存在恢复材料），拒绝开始新轮转", nil)
		}
	}
	return nil
}

// rotateLocked 在超过阈值时轮转：预写日志保护的多步文件事务。
// 任一步失败都精确回滚；回滚完成才清理日志；失败返回分类错误。
func (s *Store) rotateLocked() error {
	if s.maxBytes <= 0 {
		return nil
	}
	info, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法读取历史文件信息", err)
	}
	if info.Size() < s.maxBytes {
		return nil
	}
	// 恢复材料仍在（上次轮转未恢复完）→ 拒绝新轮转覆盖材料。
	if err := s.guardRecoveryMaterials(); err != nil {
		return err
	}
	if s.file != nil {
		s.file.Close()
		s.file = nil
	}
	// 代次在轮转开始时递增（轮转全程持锁）：快照查询经互斥锁同步的
	// 代次复核要么看到轮转前的完整旧布局，要么得到可识别的失效错误，
	// 绝不会把轮转中间文件布局的数据当作有效快照返回。
	s.generation++
	plan, pErr := s.rotatePlanLocked()
	if pErr != nil {
		return pErr
	}
	j := &rotateJournal{Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: plan}
	if wErr := s.writeRotateJournal(j); wErr != nil {
		return core.NewError(core.ErrStorage, "audit.rotate", "无法写入轮转日志，轮转未开始", wErr)
	}
	if err := s.executeRotateSteps(j, j.Done); err != nil {
		// 执行失败：精确回滚已产生效果的步骤（逐项检查结果）。
		if rErr := s.rollbackJournalLocked(j); rErr != nil {
			return core.NewError(core.ErrStorage, "audit.rotate",
				"轮转失败且回滚未完成，已保留全部恢复材料，请排除占用后重新打开",
				errors.Join(err, rErr))
		}
		j.Phase = rotatePhaseAborted
		if wErr := s.writeRotateJournal(j); wErr != nil {
			return core.NewError(core.ErrStorage, "audit.rotate",
				"轮转已回滚但日志标记失败，已保留现场", wErr)
		}
		if rmErr := os.Remove(s.rotateJournalPath()); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return core.NewError(core.ErrStorage, "audit.rotate",
				"轮转已回滚但日志清理失败，已保留现场", rmErr)
		}
		return core.NewError(core.ErrStorage, "audit.rotate",
			"轮转移位失败，已回滚到轮转前状态", err)
	}
	// 轮转已全部完成；日志残留指向"全部完成"状态，下次打开仅补删日志。
	_ = os.Remove(s.rotateJournalPath())
	s.activeKeys, s.archiveKeys = nil, nil
	return nil
}
