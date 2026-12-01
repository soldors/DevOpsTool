package schemacmp

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// comparer 持有一次对照的公共判定前提。
type comparer struct {
	fold            foldInfo
	leftRule        IdentifierRule
	rightRule       IdentifierRule
	scopeComparable bool
}

// itemPair 是一对按名称归属的子对象下标；proven 表示该归属可作为判定依据。
type itemPair struct {
	left   int
	right  int
	proven bool
}

func push(rd *RelationDiff, change Change) {
	rd.Changes = append(rd.Changes, change)
}

// takePair 从候选下标桶里取出第一个尚未配对的下标。
// 折叠匹配会先占用某个右侧下标，若不跳过已占用者，同一右侧条目会被两条左侧条目重复配对。
func takePair(bucket []int, used []bool) (int, []int, bool) {
	for len(bucket) > 0 {
		j := bucket[0]
		bucket = bucket[1:]
		if !used[j] {
			return j, bucket, true
		}
	}
	return 0, bucket, false
}

// matchByName 先按原始名称精确配对，再在允许时按折叠键配对。
func matchByName(left, right []string, fold foldInfo) (pairs []itemPair, leftOnly, rightOnly []int) {
	exact := make(map[string][]int, len(right))
	folded := make(map[string][]int)
	for i, name := range right {
		exact[name] = append(exact[name], i)
		if fold.enabled {
			key := foldKey(name)
			folded[key] = append(folded[key], i)
		}
	}
	used := make([]bool, len(right))
	for i, name := range left {
		if j, rest, ok := takePair(exact[name], used); ok {
			exact[name] = rest
			used[j] = true
			pairs = append(pairs, itemPair{left: i, right: j, proven: true})
			continue
		}
		if fold.enabled {
			key := foldKey(name)
			if j, rest, ok := takePair(folded[key], used); ok {
				folded[key] = rest
				used[j] = true
				pairs = append(pairs, itemPair{left: i, right: j, proven: fold.proven})
				continue
			}
		}
		leftOnly = append(leftOnly, i)
	}
	for i := range right {
		if !used[i] {
			rightOnly = append(rightOnly, i)
		}
	}
	return pairs, leftOnly, rightOnly
}

// matchRenames 在剩余条目里找「同定义不同名」的一对一配对。
//
// 一对一是下限：同签名出现多次时无法证明谁改成了谁，保持为增删。
func matchRenames(leftSigs, rightSigs map[int]string) (renames [][2]int, leftOnly, rightOnly []int) {
	leftIdx := sortedKeys(leftSigs)
	rightIdx := sortedKeys(rightSigs)
	bySig := make(map[string][]int, len(rightIdx))
	for _, j := range rightIdx {
		if rightSigs[j] == "" {
			continue
		}
		bySig[rightSigs[j]] = append(bySig[rightSigs[j]], j)
	}
	taken := make(map[int]bool)
	for _, i := range leftIdx {
		sig := leftSigs[i]
		if sig == "" {
			continue
		}
		if countSignature(leftSigs, sig) != 1 || countSignature(rightSigs, sig) != 1 {
			continue
		}
		if len(bySig[sig]) != 1 {
			continue
		}
		j := bySig[sig][0]
		if taken[j] {
			continue
		}
		taken[j] = true
		renames = append(renames, [2]int{i, j})
	}
	for _, i := range leftIdx {
		if !containsLeft(renames, i) {
			leftOnly = append(leftOnly, i)
		}
	}
	for _, j := range rightIdx {
		if !taken[j] && rightSigs[j] != "" {
			rightOnly = append(rightOnly, j)
		}
	}
	return renames, leftOnly, rightOnly
}

func sortedKeys(values map[int]string) []int {
	out := make([]int, 0, len(values))
	for k := range values {
		out = append(out, k)
	}
	sortInts(out)
	return out
}

func countSignature(sigs map[int]string, want string) int {
	var n int
	for _, s := range sigs {
		if s == want {
			n++
		}
	}
	return n
}

func containsLeft(pairs [][2]int, i int) bool {
	for _, p := range pairs {
		if p[0] == i {
			return true
		}
	}
	return false
}

func sortInts(values []int) {
	sort.SliceStable(values, func(i, j int) bool { return values[i] < values[j] })
}

func relationIdentity(rel Relation) string { return rel.Schema + "\x00" + rel.Name }

func matchRelations(left, right []Relation, fold foldInfo) (pairs []itemPair, leftOnly, rightOnly []int) {
	return matchByName(relationNames(left), relationNames(right), fold)
}

func relationNames(rels []Relation) []string {
	out := make([]string, len(rels))
	for i, rel := range rels {
		out[i] = relationIdentity(rel)
	}
	return out
}

// aspectObservable 报告关系的某一采集侧在两侧是否均可作为「已完整读取」的依据。
func aspectObservable(rel Relation, aspect string) bool {
	if !rel.Readable {
		return false
	}
	for _, c := range rel.Coverage {
		if c.Aspect == aspect && !c.Status.Observable() {
			return false
		}
	}
	return true
}

// expressionObservable 报告两侧的表达式文本是否完整（未被目录截断）。
func expressionObservable(left, right Relation) bool {
	return aspectObservable(left, AspectExpressions) && aspectObservable(right, AspectExpressions)
}

func sidesObservable(left, right Relation, aspect string) bool {
	return aspectObservable(left, aspect) && aspectObservable(right, aspect)
}

// absentRelation 处理只在某一侧出现的对象：只有当缺席一侧能证明清单完整、且该对象类型
// 确实在对照侧的采集面内时，才判为增删。
func (c *comparer) absentRelation(diff *Diff, present Relation, other *Snapshot, kind ChangeKind) {
	rd := RelationDiff{Key: relationIdentity(present), Name: present.Name, Kind: kind}
	if kind == ChangeRemoved {
		rd.LeftName = present.Name
	} else {
		rd.RightName = present.Name
	}
	switch {
	case !c.scopeComparable:
		rd.Kind = ChangeIndeterminate
		rd.Reasons = append(rd.Reasons, "两侧架构范围不等，缺席项不能判定为"+string(kind))
	case !other.Complete():
		rd.Kind = ChangeIndeterminate
		rd.Reasons = append(rd.Reasons, "对照侧无法证明目录清单完整："+absenceReason(other))
		rd.Evidence = append(rd.Evidence, gapEvidence(other)...)
	}
	if covered, note, declared := relationKindCovered(other, present.Kind); !covered {
		rd.Kind = ChangeIndeterminate
		rd.Reasons = append(rd.Reasons, fmt.Sprintf(
			"对照侧未把 %s 类型纳入枚举范围，缺席只能是未采集，不能判定为%s", present.Kind, string(kind)))
		if declared {
			rd.Evidence = append(rd.Evidence, note)
		}
	}
	if rd.Kind == kind {
		push(&rd, Change{Aspect: SideRelation, Field: "presence", Target: present.Name,
			Left:  presenceText(present, kind == ChangeRemoved),
			Right: presenceText(present, kind == ChangeAdded), Proven: true,
			Note: "对象整体" + string(kind)})
	}
	diff.Relations = append(diff.Relations, rd)
}

// relationKindCovered 报告对照快照是否枚举过该对象类型。
//
// 优先采用 provider 的显式声明（Extra）；只声明「不完整」而未列出类型时，
// 保守退化为「该类型在对照侧已被观测到」才算覆盖；完全没有声明时视为不限类型。
func relationKindCovered(other *Snapshot, kind string) (bool, Coverage, bool) {
	for _, list := range [][]Coverage{other.Coverage, other.Scope.Notes} {
		for _, cv := range list {
			if cv.Aspect == AspectRelationKinds {
				return kindCoveredBy(cv, other, kind), cv, true
			}
		}
	}
	return true, Coverage{}, false
}

func kindCoveredBy(cv Coverage, other *Snapshot, kind string) bool {
	if declared, ok := cv.Extra[kind]; ok {
		return declared == 1
	}
	if cv.Status.Observable() {
		return true
	}
	for _, rel := range other.Relations {
		if rel.Kind == kind {
			return true
		}
	}
	return false
}

func presenceText(rel Relation, onSide bool) string {
	if !onSide {
		return ""
	}
	return rel.Kind
}

func absenceReason(other *Snapshot) string {
	switch other.Scope.Relations {
	case CoverageUnavailable:
		return "目录条目不可见（权限所限），未观测不等于不存在"
	case CoverageLimited:
		return "清单受对象级权限所限，未观测不等于不存在"
	case CoveragePartial:
		return "采集被预算截断，清单不完整"
	default:
		if !other.Complete() {
			return "快照范围声明不支持完整删除判定"
		}
		return "范围声明完整"
	}
}

func gapEvidence(other *Snapshot) []Coverage {
	var out []Coverage
	for _, cv := range other.Coverage {
		switch cv.Aspect {
		case AspectEnumeration, AspectBudget, AspectConsistency, AspectCatalogAccess:
			if !cv.Status.Observable() {
				out = append(out, cv)
			}
		}
	}
	for _, cv := range other.Scope.Notes {
		switch cv.Aspect {
		case AspectEnumeration, AspectBudget, AspectConsistency, AspectCatalogAccess:
			if !cv.Status.Observable() {
				out = append(out, cv)
			}
		}
	}
	return out
}

func (c *comparer) compareRelation(diff *Diff, left, right Relation, nameProven bool) {
	rd := RelationDiff{
		Key: relationIdentity(left), Name: right.Name,
		LeftName: left.Name, RightName: right.Name, Kind: ChangeModified,
	}
	c.noteFoldName(&rd, SideRelation, left.Name, right.Name, nameProven)
	if left.Kind != right.Kind {
		push(&rd, Change{Aspect: SideRelation, Field: "kind", Target: right.Name,
			Left: left.Kind, Right: right.Kind, Proven: true, Note: "同一名称在两侧的关系类型不同"})
	}
	if left.Readable != right.Readable {
		push(&rd, Change{Aspect: SideRelation, Field: "readable", Target: right.Name,
			Left: boolText(left.Readable), Right: boolText(right.Readable), Proven: false,
			Note: "两侧的 SELECT 可见性不同，内部结构差异只能在可见侧判定"})
	}
	c.compareColumns(&rd, left, right)
	c.comparePrimaryKey(&rd, left, right)
	c.compareUniqueKeys(&rd, left, right)
	c.compareForeignKeys(&rd, left, right)
	c.compareChecks(&rd, left, right)
	c.compareIndexes(&rd, left, right)
	if !nameProven {
		// 关系仅靠未证实的折叠配对：所有成员差异都依赖这个未经证明的归属，
		// 只能作为对照证据，不得据此断言结构变化。
		for i := range rd.Changes {
			rd.Changes[i].Proven = false
		}
		rd.Reasons = append(rd.Reasons,
			"关系名仅按未证实的大小写折叠配对，成员差异只能作为对照证据，不能断定结构变化")
	}
	if len(rd.Changes) == 0 {
		diff.Summary.Unchanged++
		return
	}
	if rd.ProvenChanges() == 0 {
		// 差异全部不可证明时只是「可观测性不同」，不得冒充「结构已修改」。
		rd.Kind = ChangeIndeterminate
		rd.Reasons = append(rd.Reasons, "两侧差异均无法证明（权限或采集范围所限），按无法判定归类")
		rd.Evidence = appendRelationGaps(rd.Evidence, left, right)
	}
	diff.Relations = append(diff.Relations, rd)
}

// appendRelationGaps 汇总两侧关系内部不可完整判定的侧，作为无法判定的可解释证据。
func appendRelationGaps(dst []Coverage, left, right Relation) []Coverage {
	seen := make(map[string]struct{}, 8)
	for _, cv := range append(left.RelationIssues(), right.RelationIssues()...) {
		key := cv.Aspect + "\x00" + string(cv.Status) + "\x00" + cv.Reason
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		dst = append(dst, cv)
	}
	return dst
}

// noteFoldName 记录「仅大小写不同」的名称配对：规则一致时语义等同，不产生差异；
// 规则不一致（含 uncertain）时归为无法判定。
func (c *comparer) noteFoldName(rd *RelationDiff, aspect, left, right string, proven bool) {
	if left == right || proven {
		return
	}
	push(rd, Change{Aspect: aspect, Field: "nameCase", Target: left + " → " + right, Left: left, Right: right,
		Proven: false, Note: "名称仅在大小写折叠后相同，两侧标识符规则不一致，无法判定是否为重命名"})
}

// target 给出差异指向的对象名。左右名称必须各自取自对应侧的名称集合：
// itemPair 的两个下标分属两侧，用同一集合索引两侧下标会指错对象，长度不等时直接越界。
func (c *comparer) target(p itemPair, leftNames, rightNames []string) string {
	if p.proven || leftNames[p.left] == rightNames[p.right] {
		return rightNames[p.right]
	}
	return leftNames[p.left] + " → " + rightNames[p.right]
}

func (c *comparer) compareColumns(rd *RelationDiff, left, right Relation) {
	lcols, rcols := left.Columns, right.Columns
	observable := sidesObservable(left, right, AspectColumns)
	exprOK := expressionObservable(left, right)
	lnames, rnames := columnNames(lcols), columnNames(rcols)
	pairs, leftOnly, rightOnly := matchByName(lnames, rnames, c.fold)
	for _, p := range pairs {
		l, r := lcols[p.left], rcols[p.right]
		target := c.target(p, lnames, rnames)
		c.noteFoldName(rd, SideColumns, l.Name, r.Name, p.proven)
		// 列名仅靠未证实的折叠配对时，该对字段差异都依赖未证明的归属，只能作为对照证据。
		pairProven := p.proven
		pairObservable := observable && pairProven
		pairNote := func(base string) string {
			if !pairProven {
				return "列名仅按未证实的大小写折叠配对，该字段差异只能作为对照证据"
			}
			return base
		}
		if l.Position != r.Position {
			push(rd, Change{Aspect: SideColumns, Field: "position", Target: target,
				Left: strconv.Itoa(l.Position), Right: strconv.Itoa(r.Position), Proven: pairProven,
				Note: pairNote("列顺序变化")})
		}
		lt, rt := NormalizeType(l.DataType), NormalizeType(r.DataType)
		if lt != rt {
			push(rd, Change{Aspect: SideColumns, Field: "type", Target: target,
				Left: l.DataType, Right: r.DataType, LeftNorm: lt, RightNorm: rt, Proven: pairObservable,
				Note: pairNote(noteIf(!observable, "类型参数不同，但该侧列结构未证明完整"))})
		}
		if l.Nullable != r.Nullable {
			push(rd, Change{Aspect: SideColumns, Field: "nullable", Target: target,
				Left: boolText(l.Nullable), Right: boolText(r.Nullable), Proven: pairObservable,
				Note: pairNote(noteIf(!observable, "NULL 约束不同，但该侧列结构未证明完整"))})
		}
		if l.DefaultNorm != r.DefaultNorm {
			proven := pairObservable && exprOK
			push(rd, Change{Aspect: SideColumns, Field: "default", Target: target,
				Left: l.DefaultRaw, Right: r.DefaultRaw, LeftNorm: l.DefaultNorm, RightNorm: r.DefaultNorm,
				Proven: proven, Note: noteIf(!proven, "默认值归一后不同，但未证明可判定，保留目录原文对照")})
		} else if l.DefaultRaw != r.DefaultRaw {
			push(rd, Change{Aspect: SideColumns, Field: "defaultText", Target: target,
				Left: l.DefaultRaw, Right: r.DefaultRaw, LeftNorm: l.DefaultNorm, RightNorm: r.DefaultNorm,
				Proven: false, Note: "默认值文本不同但可证明等价（空白、冗余括号、大小写归一），不计为结构差异"})
		}
		if l.DefaultKind != r.DefaultKind {
			push(rd, Change{Aspect: SideColumns, Field: "defaultKind", Target: target,
				Left: l.DefaultKind, Right: r.DefaultKind, Proven: pairObservable, Note: pairNote("")})
		}
		if NormalizeExpression(l.Identity) != NormalizeExpression(r.Identity) {
			push(rd, Change{Aspect: SideColumns, Field: "identity", Target: target,
				Left: l.Identity, Right: r.Identity, Proven: pairObservable, Note: pairNote("标识列/序列来源不同")})
		}
		if NormalizeExpression(l.Computed) != NormalizeExpression(r.Computed) {
			push(rd, Change{Aspect: SideColumns, Field: "computed", Target: target,
				Left: l.Computed, Right: r.Computed, Proven: pairObservable && exprOK, Note: pairNote("生成列表达式不同")})
		}
		if NormalizeType(l.Generated) != NormalizeType(r.Generated) {
			push(rd, Change{Aspect: SideColumns, Field: "generated", Target: target,
				Left: l.Generated, Right: r.Generated, Proven: pairObservable, Note: pairNote("")})
		}
		if NormalizeType(l.Collation) != NormalizeType(r.Collation) {
			push(rd, Change{Aspect: SideColumns, Field: "collation", Target: target,
				Left: l.Collation, Right: r.Collation, Proven: pairObservable, Note: pairNote("")})
		}
		if strings.TrimSpace(l.Comment) != strings.TrimSpace(r.Comment) {
			push(rd, Change{Aspect: SideColumns, Field: "comment", Target: target,
				Left: l.Comment, Right: r.Comment, Proven: pairProven, Note: pairNote("注释差异不改变可执行结构")})
		}
	}
	leftSigs, rightSigs := map[int]string{}, map[int]string{}
	for _, i := range leftOnly {
		leftSigs[i] = columnSignature(lcols[i])
	}
	for _, j := range rightOnly {
		rightSigs[j] = columnSignature(rcols[j])
	}
	renames, leftOnly, rightOnly := matchRenames(leftSigs, rightSigs)
	for _, pair := range renames {
		push(rd, Change{Aspect: SideColumns, Field: "rename", Target: lcols[pair[0]].Name + " → " + rcols[pair[1]].Name,
			Left: lcols[pair[0]].Name, Right: rcols[pair[1]].Name, Proven: false,
			Note: "类型、NULL 与默认值完全一致，仅名称不同：目录元数据无法证明是重命名还是增删同现"})
	}
	for _, i := range leftOnly {
		push(rd, Change{Aspect: SideColumns, Field: "presence", Target: lcols[i].Name, Left: lcols[i].DataType,
			Proven: observable, Note: presenceNote(observable, "左侧存在、右侧不存在")})
	}
	for _, j := range rightOnly {
		push(rd, Change{Aspect: SideColumns, Field: "presence", Target: rcols[j].Name, Right: rcols[j].DataType,
			Proven: observable, Note: presenceNote(observable, "右侧新增列")})
	}
}

func presenceNote(observable bool, base string) string {
	if observable {
		return base
	}
	return base + "（该侧结构未证明完整，不作为删除判定）"
}

func (c *comparer) comparePrimaryKey(rd *RelationDiff, left, right Relation) {
	observable := sidesObservable(left, right, AspectPrimaryKeys)
	l, r := left.PrimaryKey, right.PrimaryKey
	switch {
	case l == nil && r == nil:
		return
	case l == nil:
		push(rd, Change{Aspect: SidePrimaryKey, Field: "presence", Target: r.Name, Right: keySignature(*r),
			Proven: observable, Note: presenceNote(observable, "右侧新增主键")})
	case r == nil:
		push(rd, Change{Aspect: SidePrimaryKey, Field: "presence", Target: l.Name, Left: keySignature(*l),
			Proven: observable, Note: presenceNote(observable, "主键在右侧不存在")})
	default:
		if l.Name != r.Name {
			push(rd, Change{Aspect: SidePrimaryKey, Field: "name", Target: l.Name + " → " + r.Name,
				Left: l.Name, Right: r.Name, Proven: observable,
				Note: noteIf(observable, "主键约束名称不同")})
		}
		c.compareKeyColumns(rd, SidePrimaryKey, r.Name, keyColumnsText(l.Columns), keyColumnsText(r.Columns),
			observable, "主键列顺序或组成")
		if boolValue(l.NullsNotDistinct) != boolValue(r.NullsNotDistinct) {
			push(rd, Change{Aspect: SidePrimaryKey, Field: "nullsNotDistinct", Target: r.Name,
				Left: boolTextPtr(l.NullsNotDistinct), Right: boolTextPtr(r.NullsNotDistinct), Proven: observable})
		}
	}
}

func (c *comparer) compareKeyColumns(rd *RelationDiff, aspect, target, left, right string, observable bool, note string) {
	if left == right {
		return
	}
	push(rd, Change{Aspect: aspect, Field: "columns", Target: target, Left: left, Right: right,
		Proven: observable, Note: noteIf(!observable, note+"（该侧键/索引结构未证明完整）")})
}

// downgradePairEvidence 把某个成员配对产生的差异降级为对照证据。
// 仅当配对本身未经证明（例如名称只在标识符规则不一致时折叠相同）时调用；
// 同一关系里其他独立证实的差异不受影响，仍可把关系判为 modified。
func downgradePairEvidence(rd *RelationDiff, start int, proven bool) {
	if proven {
		return
	}
	for i := start; i < len(rd.Changes); i++ {
		rd.Changes[i].Proven = false
	}
}

func (c *comparer) compareUniqueKeys(rd *RelationDiff, left, right Relation) {
	observable := sidesObservable(left, right, AspectUniqueKeys)
	lnames, rnames := keyNames(left.UniqueKeys), keyNames(right.UniqueKeys)
	pairs, leftOnly, rightOnly := matchByName(lnames, rnames, c.fold)
	for _, p := range pairs {
		start := len(rd.Changes)
		l, r := left.UniqueKeys[p.left], right.UniqueKeys[p.right]
		target := c.target(p, lnames, rnames)
		c.noteFoldName(rd, SideUniqueKeys, l.Name, r.Name, p.proven)
		c.compareKeyColumns(rd, SideUniqueKeys, target, keyColumnsText(l.Columns), keyColumnsText(r.Columns),
			observable, "唯一键列顺序或组成")
		if boolValue(l.NullsNotDistinct) != boolValue(r.NullsNotDistinct) {
			push(rd, Change{Aspect: SideUniqueKeys, Field: "nullsNotDistinct", Target: target,
				Left: boolTextPtr(l.NullsNotDistinct), Right: boolTextPtr(r.NullsNotDistinct), Proven: observable})
		}
		downgradePairEvidence(rd, start, p.proven)
	}
	leftSigs, rightSigs := map[int]string{}, map[int]string{}
	for _, i := range leftOnly {
		leftSigs[i] = keySignature(left.UniqueKeys[i])
	}
	for _, j := range rightOnly {
		rightSigs[j] = keySignature(right.UniqueKeys[j])
	}
	renames, leftOnly, rightOnly := matchRenames(leftSigs, rightSigs)
	for _, pair := range renames {
		push(rd, Change{Aspect: SideUniqueKeys, Field: "rename", Target: lnames[pair[0]] + " → " + rnames[pair[1]],
			Left: lnames[pair[0]], Right: rnames[pair[1]], Proven: false,
			Note: "唯一键定义一致、仅名称不同：目录元数据无法证明是重命名"})
	}
	for _, i := range leftOnly {
		push(rd, Change{Aspect: SideUniqueKeys, Field: "presence", Target: lnames[i], Left: leftSigs[i],
			Proven: observable, Note: presenceNote(observable, "左侧存在、右侧不存在")})
	}
	for _, j := range rightOnly {
		push(rd, Change{Aspect: SideUniqueKeys, Field: "presence", Target: rnames[j], Right: rightSigs[j],
			Proven: observable, Note: presenceNote(observable, "右侧新增唯一键")})
	}
}

func (c *comparer) compareForeignKeys(rd *RelationDiff, left, right Relation) {
	observable := sidesObservable(left, right, AspectForeignKeys)
	lnames, rnames := foreignKeyNames(left.ForeignKeys), foreignKeyNames(right.ForeignKeys)
	pairs, leftOnly, rightOnly := matchByName(lnames, rnames, c.fold)
	for _, p := range pairs {
		start := len(rd.Changes)
		l, r := left.ForeignKeys[p.left], right.ForeignKeys[p.right]
		target := c.target(p, lnames, rnames)
		c.noteFoldName(rd, SideForeignKeys, l.Name, r.Name, p.proven)
		c.compareKeyColumns(rd, SideForeignKeys, target, keyColumnsText(l.Columns), keyColumnsText(r.Columns),
			observable, "外键列顺序或组成")
		if lref, rref := foreignRefText(l), foreignRefText(r); lref != rref {
			proven := observable && refInScope(l) && refInScope(r)
			push(rd, Change{Aspect: SideForeignKeys, Field: "reference", Target: target, Left: lref, Right: rref,
				Proven: proven,
				Note:   noteIf(!proven, "被引用目标不同，但对照侧无法证明该目标在本范围内存在/不存在")})
		}
		if strings.Join(l.RefColumns, ",") != strings.Join(r.RefColumns, ",") {
			push(rd, Change{Aspect: SideForeignKeys, Field: "refColumns", Target: target,
				Left: strings.Join(l.RefColumns, ", "), Right: strings.Join(r.RefColumns, ", "), Proven: observable})
		}
		for _, field := range []struct{ name, l, r string }{
			{"onDelete", l.OnDelete, r.OnDelete},
			{"onUpdate", l.OnUpdate, r.OnUpdate},
			{"match", l.MatchType, r.MatchType},
			{"deferrable", l.Deferrable, r.Deferrable},
			{"enforced", l.Enforced, r.Enforced},
		} {
			if field.l != field.r {
				push(rd, Change{Aspect: SideForeignKeys, Field: field.name, Target: target,
					Left: field.l, Right: field.r, Proven: observable})
			}
		}
		downgradePairEvidence(rd, start, p.proven)
	}
	leftSigs, rightSigs := map[int]string{}, map[int]string{}
	for _, i := range leftOnly {
		leftSigs[i] = fkSignature(left.ForeignKeys[i])
	}
	for _, j := range rightOnly {
		rightSigs[j] = fkSignature(right.ForeignKeys[j])
	}
	renames, leftOnly, rightOnly := matchRenames(leftSigs, rightSigs)
	for _, pair := range renames {
		push(rd, Change{Aspect: SideForeignKeys, Field: "rename", Target: lnames[pair[0]] + " → " + rnames[pair[1]],
			Left: lnames[pair[0]], Right: rnames[pair[1]], Proven: false,
			Note: "外键定义一致、仅名称不同：目录元数据无法证明是重命名"})
	}
	for _, i := range leftOnly {
		push(rd, Change{Aspect: SideForeignKeys, Field: "presence", Target: lnames[i], Left: leftSigs[i],
			Proven: observable, Note: presenceNote(observable, "左侧存在、右侧不存在")})
	}
	for _, j := range rightOnly {
		push(rd, Change{Aspect: SideForeignKeys, Field: "presence", Target: rnames[j], Right: rightSigs[j],
			Proven: observable, Note: presenceNote(observable, "右侧新增外键")})
	}
}

func (c *comparer) compareChecks(rd *RelationDiff, left, right Relation) {
	observable := sidesObservable(left, right, AspectChecks)
	exprOK := expressionObservable(left, right)
	lnames, rnames := checkNames(left.Checks), checkNames(right.Checks)
	pairs, leftOnly, rightOnly := matchByName(lnames, rnames, c.fold)
	for _, p := range pairs {
		start := len(rd.Changes)
		l, r := left.Checks[p.left], right.Checks[p.right]
		target := c.target(p, lnames, rnames)
		c.noteFoldName(rd, SideChecks, l.Name, r.Name, p.proven)
		ln, rn := normalizedCheck(l), normalizedCheck(r)
		if ln != rn {
			proven := observable && exprOK
			push(rd, Change{Aspect: SideChecks, Field: "expression", Target: target,
				Left: l.Expr, Right: r.Expr, LeftNorm: ln, RightNorm: rn, Proven: proven,
				Note: noteIf(!proven, "检查约束表达式不同，但目录文本可能被截断或该侧约束未证明完整")})
		} else if l.Expr != r.Expr {
			push(rd, Change{Aspect: SideChecks, Field: "expressionText", Target: target,
				Left: l.Expr, Right: r.Expr, LeftNorm: ln, RightNorm: rn, Proven: false,
				Note: "表达式文本不同但可证明等价（空白、括号、大小写归一），不计为结构差异"})
		}
		if l.Enforced != r.Enforced {
			push(rd, Change{Aspect: SideChecks, Field: "enforced", Target: target,
				Left: l.Enforced, Right: r.Enforced, Proven: observable})
		}
		downgradePairEvidence(rd, start, p.proven)
	}
	leftSigs, rightSigs := map[int]string{}, map[int]string{}
	for _, i := range leftOnly {
		leftSigs[i] = checkSignature(left.Checks[i])
	}
	for _, j := range rightOnly {
		rightSigs[j] = checkSignature(right.Checks[j])
	}
	renames, leftOnly, rightOnly := matchRenames(leftSigs, rightSigs)
	for _, pair := range renames {
		push(rd, Change{Aspect: SideChecks, Field: "rename", Target: lnames[pair[0]] + " → " + rnames[pair[1]],
			Left: lnames[pair[0]], Right: rnames[pair[1]], Proven: false,
			Note: "检查约束表达式一致、仅名称不同：目录元数据无法证明是重命名"})
	}
	for _, i := range leftOnly {
		push(rd, Change{Aspect: SideChecks, Field: "presence", Target: lnames[i], Left: leftSigs[i],
			Proven: observable, Note: presenceNote(observable, "左侧存在、右侧不存在")})
	}
	for _, j := range rightOnly {
		push(rd, Change{Aspect: SideChecks, Field: "presence", Target: rnames[j], Right: rightSigs[j],
			Proven: observable, Note: presenceNote(observable, "右侧新增检查约束")})
	}
}

func (c *comparer) compareIndexes(rd *RelationDiff, left, right Relation) {
	observable := sidesObservable(left, right, AspectIndexes)
	exprOK := expressionObservable(left, right)
	lnames, rnames := indexNames(left.Indexes), indexNames(right.Indexes)
	pairs, leftOnly, rightOnly := matchByName(lnames, rnames, c.fold)
	for _, p := range pairs {
		start := len(rd.Changes)
		l, r := left.Indexes[p.left], right.Indexes[p.right]
		target := c.target(p, lnames, rnames)
		c.noteFoldName(rd, SideIndexes, l.Name, r.Name, p.proven)
		if NormalizeType(l.Method) != NormalizeType(r.Method) {
			push(rd, Change{Aspect: SideIndexes, Field: "method", Target: target,
				Left: l.Method, Right: r.Method, LeftNorm: NormalizeType(l.Method), RightNorm: NormalizeType(r.Method),
				Proven: observable, Note: "索引访问方法不同"})
		}
		if l.Unique != r.Unique {
			push(rd, Change{Aspect: SideIndexes, Field: "unique", Target: target,
				Left: boolText(l.Unique), Right: boolText(r.Unique), Proven: observable})
		}
		if l.Primary != r.Primary {
			push(rd, Change{Aspect: SideIndexes, Field: "primary", Target: target,
				Left: boolText(l.Primary), Right: boolText(r.Primary), Proven: observable})
		}
		if (l.Clustered != nil || r.Clustered != nil) && boolValue(l.Clustered) != boolValue(r.Clustered) {
			push(rd, Change{Aspect: SideIndexes, Field: "clustered", Target: target,
				Left: boolTextPtr(l.Clustered), Right: boolTextPtr(r.Clustered), Proven: observable,
				Note: "聚集性不同（仅 SQL Server 声明）"})
		}
		if (l.Valid != nil || r.Valid != nil) && boolValue(l.Valid) != boolValue(r.Valid) {
			push(rd, Change{Aspect: SideIndexes, Field: "valid", Target: target,
				Left: boolTextPtr(l.Valid), Right: boolTextPtr(r.Valid), Proven: false,
				Note: "索引有效性状态不同（构建中/禁用），属运行态而非结构定义"})
		}
		c.compareKeyColumns(rd, SideIndexes, target, keyColumnsText(l.Columns), keyColumnsText(r.Columns),
			observable, "索引键列顺序、方向、NULL 位置或 INCLUDE 组成")
		lpred, rpred := normalizedPredicate(l), normalizedPredicate(r)
		if lpred != rpred {
			proven := observable && exprOK
			push(rd, Change{Aspect: SideIndexes, Field: "predicate", Target: target,
				Left: l.Predicate, Right: r.Predicate, LeftNorm: lpred, RightNorm: rpred, Proven: proven,
				Note: noteIf(!proven, "过滤谓词不同，但文本可能被截断或该侧索引未证明完整")})
		} else if l.Predicate != r.Predicate {
			push(rd, Change{Aspect: SideIndexes, Field: "predicateText", Target: target,
				Left: l.Predicate, Right: r.Predicate, LeftNorm: lpred, RightNorm: rpred, Proven: false,
				Note: "谓词文本不同但可证明等价，不计为结构差异"})
		}
		if NormalizeExpression(l.Definition) != NormalizeExpression(r.Definition) {
			push(rd, Change{Aspect: SideIndexes, Field: "definition", Target: target,
				Left: l.Definition, Right: r.Definition, Proven: false,
				Note: "索引定义原文不同，仅作对照（含对象名与排版，不单独作为结构判定）"})
		}
		downgradePairEvidence(rd, start, p.proven)
	}
	leftSigs, rightSigs := map[int]string{}, map[int]string{}
	for _, i := range leftOnly {
		leftSigs[i] = indexSignature(left.Indexes[i])
	}
	for _, j := range rightOnly {
		rightSigs[j] = indexSignature(right.Indexes[j])
	}
	renames, leftOnly, rightOnly := matchRenames(leftSigs, rightSigs)
	for _, pair := range renames {
		push(rd, Change{Aspect: SideIndexes, Field: "rename", Target: lnames[pair[0]] + " → " + rnames[pair[1]],
			Left: lnames[pair[0]], Right: rnames[pair[1]], Proven: false,
			Note: "索引定义一致、仅名称不同：目录元数据无法证明是重命名还是增删同现"})
	}
	for _, i := range leftOnly {
		push(rd, Change{Aspect: SideIndexes, Field: "presence", Target: lnames[i], Left: leftSigs[i],
			Proven: observable, Note: presenceNote(observable, "左侧存在、右侧不存在")})
	}
	for _, j := range rightOnly {
		push(rd, Change{Aspect: SideIndexes, Field: "presence", Target: rnames[j], Right: rightSigs[j],
			Proven: observable, Note: presenceNote(observable, "右侧新增索引")})
	}
}

func columnNames(cols []Column) []string {
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = col.Name
	}
	return out
}

func keyNames(keys []Key) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k.Name
	}
	return out
}

func foreignKeyNames(keys []ForeignKey) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k.Name
	}
	return out
}

func checkNames(checks []Check) []string {
	out := make([]string, len(checks))
	for i, ch := range checks {
		out[i] = ch.Name
	}
	return out
}

func indexNames(indexes []Index) []string {
	out := make([]string, len(indexes))
	for i, idx := range indexes {
		out[i] = idx.Name
	}
	return out
}

func keyColumnsText(cols []KeyColumn) string {
	parts := make([]string, 0, len(cols))
	for _, col := range cols {
		flag := "asc"
		if col.Descending {
			flag = "desc"
		}
		nulls := ""
		if col.NullsFirst != nil {
			if *col.NullsFirst {
				nulls = " nulls first"
			} else {
				nulls = " nulls last"
			}
		}
		role := "key"
		if col.Included {
			role = "include"
		}
		parts = append(parts, col.KeyLabel()+" "+flag+nulls+" "+role)
	}
	return strings.Join(parts, ", ")
}

func foreignRefText(fk ForeignKey) string {
	parts := make([]string, 0, 3)
	if fk.RefDatabase != "" {
		parts = append(parts, fk.RefDatabase)
	}
	parts = append(parts, fk.RefSchema, fk.RefTable)
	return strings.Join(parts, ".")
}

func refInScope(fk ForeignKey) bool { return fk.RefInScope == nil || *fk.RefInScope }

func normalizedPredicate(idx Index) string {
	if idx.PredicateNorm != "" {
		return idx.PredicateNorm
	}
	return NormalizeExpression(idx.Predicate)
}

func normalizedCheck(ch Check) string {
	if ch.ExprNorm != "" {
		return ch.ExprNorm
	}
	return NormalizeExpression(ch.Expr)
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func boolTextPtr(value *bool) string {
	if value == nil {
		return ""
	}
	return boolText(*value)
}

func boolValue(value *bool) bool { return value != nil && *value }

func noteIf(condition bool, message string) string {
	if condition {
		return message
	}
	return ""
}

func indexSignature(idx Index) string {
	return strings.Join([]string{
		NormalizeType(idx.Method), boolText(idx.Unique), boolText(idx.Primary), boolTextPtr(idx.Clustered),
		keyColumnsText(idx.Columns), normalizedPredicate(idx),
	}, "|")
}

func keySignature(key Key) string {
	return strings.Join([]string{keyColumnsText(key.Columns), boolTextPtr(key.NullsNotDistinct)}, "|")
}

func columnSignature(col Column) string {
	return strings.Join([]string{
		NormalizeType(col.DataType), boolText(col.Nullable), col.DefaultNorm, col.DefaultKind,
		NormalizeExpression(col.Identity), NormalizeExpression(col.Computed), NormalizeType(col.Generated),
	}, "|")
}

func fkSignature(fk ForeignKey) string {
	return strings.Join([]string{
		keyColumnsText(fk.Columns), foreignRefText(fk), strings.Join(fk.RefColumns, ","),
		fk.OnDelete, fk.OnUpdate, fk.MatchType, fk.Deferrable, fk.Enforced,
	}, "|")
}

func checkSignature(ch Check) string { return normalizedCheck(ch) }

// finalizeDiff 汇总计数；两侧关系数取自冻结的 Side，不重新读取快照。
func finalizeDiff(diff *Diff) {
	diff.Summary.LeftRelations = diff.Left.Relations
	diff.Summary.RightRelations = diff.Right.Relations
	for _, rel := range diff.Relations {
		switch rel.Kind {
		case ChangeAdded:
			diff.Summary.Added++
		case ChangeRemoved:
			diff.Summary.Removed++
		case ChangeModified:
			diff.Summary.Modified++
		case ChangeIndeterminate:
			diff.Summary.Indeterminate++
		}
		for _, change := range rel.Changes {
			if change.Proven {
				diff.Summary.ProvenChanges++
			} else {
				diff.Summary.UnprovenItems++
			}
		}
	}
	for _, change := range diff.ScopeChanges {
		if change.Proven {
			diff.Summary.ProvenChanges++
		} else {
			diff.Summary.UnprovenItems++
		}
	}
}
