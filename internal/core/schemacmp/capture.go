package schemacmp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"opstool/internal/core"
)

// 结构与规模上限：超出即显式报错或截断，不静默丢弃。
const (
	maxColumnsPerRelation  = 2000
	maxChildrenPerRelation = 4000
	maxRelationsPerSchema  = 20000
	maxDepthItems          = 64
	defaultObjectBudget    = 4000
	defaultByteBudget      = 24 << 20
	defaultTimeBudget      = 90 * time.Second
	maxTimeBudget          = 30 * time.Minute
)

// Budget 是捕获侧的时间、对象数与字节预算。零值字段使用默认上限。
type Budget struct {
	// MaxSeconds 为 0 时使用 DefaultTimeBudget；负值表示不设独立超时（仅沿用调用方 ctx）。
	MaxSeconds int
	// MaxObjects 限制纳入快照的关系数。
	MaxObjects int
	// MaxBytes 限制快照的估算结构体积。
	MaxBytes int
}

// 默认预算（文档与界面复用）。
const (
	DefaultObjectBudget = defaultObjectBudget
	DefaultByteBudget   = defaultByteBudget
)

// DefaultTimeBudget 是未显式指定时的捕获时间上限。
const DefaultTimeBudget = defaultTimeBudget

func (b Budget) normalize() (Budget, error) {
	out := b
	if out.MaxObjects == 0 {
		out.MaxObjects = defaultObjectBudget
	}
	if out.MaxBytes == 0 {
		out.MaxBytes = defaultByteBudget
	}
	if out.MaxSeconds == 0 {
		out.MaxSeconds = int(DefaultTimeBudget / time.Second)
	}
	if out.MaxObjects < 0 || out.MaxBytes < 0 || out.MaxSeconds < -1 {
		return out, invalid("schemacmp.budget", "预算不能为负（-1 仅用于时间，表示沿用调用方超时）")
	}
	if out.MaxObjects > maxRelationsPerSchema {
		return out, invalid("schemacmp.budget", fmt.Sprintf("对象预算不得超过 %d", maxRelationsPerSchema))
	}
	if out.MaxSeconds > int(maxTimeBudget/time.Second) {
		return out, invalid("schemacmp.budget", fmt.Sprintf("时间预算不得超过 %v", maxTimeBudget))
	}
	return out, nil
}

// Timeout 返回本次捕获的独立时间上限（-1 表示沿用调用方 ctx）。
func (b Budget) Timeout() time.Duration {
	if b.MaxSeconds < 0 {
		return -1
	}
	return time.Duration(b.MaxSeconds) * time.Second
}

// CaptureRequest 冻结一次捕获的输入：显式目标 + 用户选定的 schema。
type CaptureRequest struct {
	Target  core.Target
	Secrets core.Secrets
	Schema  string
	// IncludeViews 为 true 时同时纳入视图（结构事实仍仅为目录元数据）。
	IncludeViews bool
	// IncludeSystemSchemas 保留给显式验收；默认拒绝系统架构。
	IncludeSystemSchemas bool
	Budget               Budget
	// Now 供测试注入，保证同一输入产生同一 capturedAt。
	Now func() time.Time
}

// Provider 是驱动侧目录读取器（PostgreSQL / SQL Server 适配器实现）。
//
// 约定：
//   - 只执行只读目录查询，一次捕获使用同一连接与同一事务；
//   - 每个关系调用一次 Collector.Relation，返回 false 表示预算耗尽，应立即返回；
//   - 必须通过 Collector.Scope / Note 如实声明可观测范围与一致性策略；
//   - 不得读取数据行，不得返回凭据。
type Provider interface {
	Capture(ctx context.Context, req CaptureRequest, col *Collector) error
}

// Collector 收集 provider 流式产出的关系，并集中执行预算与规模校验。
type Collector struct {
	snap     *Snapshot
	budget   Budget
	targetDB string
	stopped  string
	failed   error
	seenIDs  map[string]struct{}
}

// Relation 追加一张关系；预算耗尽时返回 false（provider 应停止读取）。
func (c *Collector) Relation(rel Relation) bool {
	if c.failed != nil {
		return false
	}
	if c.stopped != "" {
		return false
	}
	if len(rel.Schema) == 0 {
		rel.Schema = c.snap.Scope.Schema
	}
	if rel.Schema != c.snap.Scope.Schema {
		c.fail(invalid("schemacmp.capture", fmt.Sprintf("返回了范围外的对象 %s.%s", rel.Schema, rel.Name)))
		return false
	}
	if rel.Name == "" || strings.ContainsRune(rel.Name, 0) {
		c.fail(invalid("schemacmp.capture", "目录返回了非法对象名"))
		return false
	}
	key := c.snap.RelationKey(rel)
	if _, dup := c.seenIDs[key]; dup {
		c.fail(invalid("schemacmp.capture", fmt.Sprintf("目录重复返回对象 %s", rel.Name)))
		return false
	}
	if len(rel.Columns) > maxColumnsPerRelation {
		c.fail(invalid("schemacmp.capture", fmt.Sprintf("关系 %s 的列数超过上限 %d", rel.Name, maxColumnsPerRelation)))
		return false
	}
	if len(c.seenIDs) >= c.budget.MaxObjects {
		c.note(Coverage{Aspect: AspectBudget, Status: CoveragePartial, Reason: fmt.Sprintf("对象预算 %d 已用尽，后续对象未采集", c.budget.MaxObjects), Visible: len(c.seenIDs), Total: -1})
		c.snap.Scope.Relations = CoveragePartial
		c.snap.Scope.RelationVisible = len(c.seenIDs)
		c.stopped = "objects"
		return false
	}
	c.seenIDs[key] = struct{}{}
	normalizeRelation(c.snap.Source.IdentifierRule, &rel)
	c.snap.Relations = append(c.snap.Relations, rel)
	c.snap.Stats.Relations = len(c.seenIDs)
	c.snap.Stats.Columns += len(rel.Columns)
	c.snap.Stats.Indexes += len(rel.Indexes)
	c.snap.Stats.Constraints += len(rel.UniqueKeys) + len(rel.ForeignKeys) + len(rel.Checks) + boolInt(rel.PrimaryKey != nil)
	c.addBytes(estimateRelationBytes(rel))
	return true
}

// Note 追加一条快照级覆盖声明。
func (c *Collector) Note(cv Coverage) {
	if c.failed != nil {
		return
	}
	if cv.Aspect == "" || !cv.Status.Valid() {
		c.fail(invalid("schemacmp.capture", "覆盖了非法的 coverage 声明"))
		return
	}
	c.snap.Coverage = append(c.snap.Coverage, cv)
	if !cv.Status.Observable() && (cv.Aspect == AspectEnumeration || cv.Aspect == AspectConsistency || cv.Aspect == AspectCatalogAccess) {
		if c.snap.Scope.Relations == CoverageComplete {
			c.snap.Scope.Relations = cv.Status
		}
	}
}

// Scope 声明目录枚举的可证明范围（权限/预算导致的缺口必须在此体现）。
func (c *Collector) Scope(obs ScopeObservation) {
	if c.failed != nil {
		return
	}
	if !obs.Enumeration.Valid() {
		c.fail(invalid("schemacmp.capture", "未知的枚举覆盖状态"))
		return
	}
	c.snap.Scope.Relations = obs.Enumeration
	c.snap.Scope.RelationTotal = obs.Total
	c.snap.Scope.RelationVisible = obs.Visible
	c.note(Coverage{Aspect: AspectEnumeration, Status: obs.Enumeration, Reason: obs.Reason, Visible: obs.Visible, Total: obs.Total})
}

// QueryCount 记录本次捕获发起的目录查询次数（供性能验收核对）。
func (c *Collector) QueryCount(n int) {
	if c.failed != nil {
		return
	}
	if n < 0 {
		c.fail(invalid("schemacmp.capture", "目录查询次数非法"))
		return
	}
	c.snap.Stats.CatalogQueries = n
}

// AddBytes 供 provider 声明关系之外的结构开销。
func (c *Collector) AddBytes(n int) {
	if c.failed != nil || n <= 0 {
		return
	}
	c.addBytes(int64(n))
}

// StoppedBy 返回预算截断原因（objects / bytes / ""）。
func (c *Collector) StoppedBy() string { return c.stopped }

// SourceUpdate 由 provider 回填来源标识（严禁写入凭据、主机与连接串）。
type SourceUpdate struct {
	EngineVersion   string
	Database        string
	CatalogIdentity string
	IdentifierRule  IdentifierRule
	Collation       string
	Consistency     string
}

// SetSource 记录引擎版本、数据库身份与标识符规则，并核对数据库归属。
func (c *Collector) SetSource(update SourceUpdate) {
	if c.failed != nil {
		return
	}
	if strings.ContainsRune(update.Database, 0) || strings.ContainsRune(update.EngineVersion, 0) {
		c.fail(invalid("schemacmp.capture", "来源标识包含非法字符"))
		return
	}
	if update.Database != "" && c.targetDB != "" && strings.TrimSpace(update.Database) != strings.TrimSpace(c.targetDB) {
		c.fail(core.NewError(core.ErrState, "schemacmp.capture",
			fmt.Sprintf("目录报告的数据库 %q 与冻结目标 %q 不一致，拒绝拼接跨库对象", update.Database, c.targetDB), nil))
		return
	}
	if update.IdentifierRule != "" {
		c.snap.Source.IdentifierRule = update.IdentifierRule
	}
	c.snap.Source.EngineVersion = update.EngineVersion
	if update.Database != "" {
		c.snap.Source.Database = update.Database
	}
	c.snap.Source.CatalogIdentity = update.CatalogIdentity
	c.snap.Source.Collation = update.Collation
	c.snap.Source.Consistency = update.Consistency
}

// Error 返回收集期间的内部错误。
func (c *Collector) Error() error { return c.failed }

func (c *Collector) note(cv Coverage) { c.snap.Coverage = append(c.snap.Coverage, cv) }

func (c *Collector) addBytes(n int64) {
	c.snap.Stats.BytesEstimate += n
	if c.snap.Stats.BytesEstimate > int64(c.budget.MaxBytes) && c.stopped == "" {
		c.note(Coverage{Aspect: AspectBudget, Status: CoveragePartial, Reason: fmt.Sprintf("结构字节预算 %d 已用尽，后续对象未采集", c.budget.MaxBytes), Visible: len(c.seenIDs), Total: -1})
		c.snap.Scope.Relations = CoveragePartial
		c.snap.Scope.RelationVisible = len(c.seenIDs)
		c.stopped = "bytes"
	}
}

func (c *Collector) fail(err error) {
	if c.failed == nil {
		c.failed = err
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// ScopeObservation 是 provider 对「本次目录清单能否视为完整」的证明。
type ScopeObservation struct {
	Enumeration CoverageStatus
	Total       int
	Visible     int
	Reason      string
}

// Capture 从显式冻结的目标与 schema 读取结构快照。
//
// 预算截断或权限受限不视为失败：返回的快照会带上 coverage 声明，且
// Snapshot.Complete() 为 false；调用方据此把「未观测」与「不存在」区分开。
func Capture(ctx context.Context, provider Provider, req CaptureRequest) (*Snapshot, error) {
	if provider == nil {
		return nil, invalid("schemacmp.capture", "缺少目录 provider")
	}
	if err := ctx.Err(); err != nil {
		return nil, wrapCapture(ctx, err, req.Secrets)
	}
	if req.Target.AssetID == "" {
		return nil, invalid("schemacmp.capture", "缺少资产标识")
	}
	if strings.TrimSpace(req.Schema) == "" {
		return nil, invalid("schemacmp.capture", "必须显式选择架构")
	}
	if strings.ContainsRune(req.Schema, 0) {
		return nil, invalid("schemacmp.capture", "架构名包含非法字符")
	}
	switch req.Target.Driver {
	case core.DriverPostgres, core.DriverMSSQL:
	default:
		return nil, invalid("schemacmp.capture", "仅支持 PostgreSQL 与 SQL Server 目录快照")
	}
	if strings.TrimSpace(req.Target.Database) == "" {
		return nil, invalid("schemacmp.capture", "快照必须绑定到显式数据库")
	}
	budget, err := req.Budget.normalize()
	if err != nil {
		return nil, err
	}
	// provider 看到归一化后的预算，statement_timeout 与客户端超时保持同一口径。
	req.Budget = budget
	captureCtx := ctx
	if timeout := budget.Timeout(); timeout > 0 {
		var cancel context.CancelFunc
		captureCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	snap := &Snapshot{
		FormatVersion: FormatVersion,
		SnapshotID:    core.NewID("snap"),
		CapturedAt:    captureNow(req),
		Source:        Source{Driver: req.Target.Driver, Database: req.Target.Database, IdentifierRule: RuleExact, ProviderOp: "schemacmp.Capture"},
		Scope:         Scope{Mode: "explicit-schema", Schema: req.Schema, Relations: CoverageComplete, RelationTotal: -1},
	}
	col := &Collector{snap: snap, budget: budget, targetDB: req.Target.Database, seenIDs: make(map[string]struct{})}
	if err := provider.Capture(captureCtx, req, col); err != nil {
		return nil, wrapCapture(captureCtx, err, req.Secrets)
	}
	if col.failed != nil {
		return nil, col.failed
	}
	if err := captureCtx.Err(); err != nil && col.stopped == "" {
		return nil, wrapCapture(captureCtx, err, req.Secrets)
	}
	snap.Sort()
	if err := snap.Validate(); err != nil {
		return nil, err
	}
	if err := Seal(snap); err != nil {
		return nil, err
	}
	return snap, nil
}

func captureNow(req CaptureRequest) time.Time {
	if req.Now != nil {
		return req.Now().UTC().Truncate(time.Second)
	}
	return time.Now().UTC().Truncate(time.Second)
}

// normalizeRelation 在采集边界完成可证明的归一化（表达式空白/冗余括号），
// 仅写入派生字段，保留原始目录文本作为对照证据。
func normalizeRelation(rule IdentifierRule, rel *Relation) {
	for i := range rel.Columns {
		col := &rel.Columns[i]
		col.DataType = NormalizeType(col.DataType)
		if col.RawType == "" {
			col.RawType = col.DataType
		}
		col.DefaultNorm = NormalizeExpression(col.DefaultRaw)
		if col.DefaultKind == "" {
			col.DefaultKind = DefaultKind(col.DefaultRaw, col.Identity)
		}
	}
	for i := range rel.Indexes {
		idx := &rel.Indexes[i]
		idx.PredicateNorm = NormalizeExpression(idx.Predicate)
		if len(idx.Columns) > maxDepthItems {
			idx.Coverage = append(idx.Coverage, Coverage{Aspect: AspectIndexes, Status: CoveragePartial, Reason: fmt.Sprintf("索引 %s 的键列数超过上限 %d", idx.Name, maxDepthItems)})
			idx.Columns = idx.Columns[:maxDepthItems]
		}
	}
	for i := range rel.Checks {
		rel.Checks[i].ExprNorm = NormalizeExpression(rel.Checks[i].Expr)
	}
}

// NormalizeType 折叠空白与内置类型的大小写，用于同引擎类型对照；原始文本仍保留。
//
// 字符串字面量与带引号标识符（PostgreSQL 的 "…"、SQL Server 的 […]）内部一律原样
// 保留：用户定义类型名在引号内区分大小写（"Status" 与 "STATUS" 是两个类型）。
// 采集、比较与结构摘要都调用本函数，保证三处使用同一规则。
func NormalizeType(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	pendingSpace := false
	var last byte
	write := func(b byte) {
		out.WriteByte(b)
		last = b
	}
	// flushSpace 处理引号外的空白：紧贴括号/逗号或位于其后的空白可证明无意义。
	flushSpace := func(next byte) {
		if !pendingSpace {
			return
		}
		pendingSpace = false
		if out.Len() == 0 || next == '(' || next == ')' || next == ',' {
			return
		}
		if last == '(' || last == ',' {
			return
		}
		write(' ')
	}
	for i := 0; i < len(value); {
		if lit, next, ok := literalSpan(value, i); ok {
			flushSpace(lit[0])
			for j := 0; j < len(lit); j++ {
				write(lit[j])
			}
			i = next
			continue
		}
		r := value[i]
		switch r {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			pendingSpace = true
		default:
			flushSpace(r)
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			write(r)
		}
		i++
	}
	return strings.TrimSpace(out.String())
}

// NormalizeExpression 只做可证明等价的文本归一：空白折叠、结尾分号剥离、外层冗余括号剥离。
//
// 字符串字面量（'…' / N'…'）与带引号标识符（"…" / […]）内部的字符一律原样保留：
// 那里的空白与大小写属于语义，一起折叠会把真实变化当成格式差异降噪掉。
// 不做类型转换推断，也不跨方言改写。
func NormalizeExpression(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	pendingSpace := false
	flush := func() {
		if pendingSpace && out.Len() > 0 {
			out.WriteByte(' ')
		}
		pendingSpace = false
	}
	for i := 0; i < len(value); {
		if lit, next, ok := literalSpan(value, i); ok {
			flush()
			out.WriteString(lit)
			i = next
			continue
		}
		switch r := value[i]; {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f':
			pendingSpace = true
		default:
			flush()
			out.WriteByte(r)
		}
		i++
	}
	trimmed := strings.TrimSpace(out.String())
	// 字面量总是以引号或 ] 收尾，因此结尾的分号一定属于表达式本身。
	trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, ";"))
	for {
		stripped, ok := stripOuterParen(trimmed)
		if !ok {
			return trimmed
		}
		trimmed = stripped
	}
}

// literalSpan 从 value[i] 起识别一个字符串字面量或带引号标识符，返回原文与结束位置。
//
// 结束符重复出现（” / "" / ]]）表示字面内容而非闭合；未闭合时取到末尾，
// 宁可少降噪也不改写语义。
func literalSpan(value string, i int) (string, int, bool) {
	var closer byte
	switch value[i] {
	case '\'', '"':
		closer = value[i]
	case '[':
		closer = ']'
	default:
		return "", 0, false
	}
	for j := i + 1; j < len(value); j++ {
		if value[j] != closer {
			continue
		}
		if j+1 < len(value) && value[j+1] == closer {
			j++
			continue
		}
		return value[i : j+1], j + 1, true
	}
	return value[i:], len(value), true
}

func stripOuterParen(value string) (string, bool) {
	if !strings.HasPrefix(value, "(") || !strings.HasSuffix(value, ")") {
		return value, false
	}
	depth := 0
	for i := 0; i < len(value); {
		if _, next, ok := literalSpan(value, i); ok {
			i = next
			continue
		}
		switch value[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(value)-1 {
				return value, false
			}
		}
		i++
	}
	if depth != 0 {
		return value, false
	}
	inner := strings.TrimSpace(value[1 : len(value)-1])
	if inner == "" {
		return value, false
	}
	return inner, true
}

// DefaultKind 归类默认值来源，便于界面解释。
func DefaultKind(raw, identity string) string {
	if strings.TrimSpace(identity) != "" {
		return "identity"
	}
	if strings.TrimSpace(raw) == "" {
		return "none"
	}
	return "expression"
}

// estimateRelationBytes 估算关系落盘体积（含字段名开销，宁可高估不误判为超限）。
func estimateRelationBytes(rel Relation) int64 {
	var total int64 = 64
	add := func(values ...string) {
		for _, v := range values {
			total += int64(len(v)) + 8
		}
	}
	add(rel.Schema, rel.Name, rel.Kind, rel.RelKind)
	for _, c := range rel.Columns {
		add(c.Name, c.DataType, c.RawType, c.TypeClass, c.DefaultRaw, c.DefaultNorm, c.DefaultKind, c.Identity, c.Generated, c.Collation, c.Comment, c.StorageState, c.Computed)
		total += 16
	}
	if rel.PrimaryKey != nil {
		add(rel.PrimaryKey.Name)
		total += int64(len(rel.PrimaryKey.Columns)) * 24
	}
	for _, k := range rel.UniqueKeys {
		add(k.Name)
		total += int64(len(k.Columns)) * 24
	}
	for _, f := range rel.ForeignKeys {
		add(f.Name, f.RefDatabase, f.RefSchema, f.RefTable, f.OnDelete, f.OnUpdate, f.MatchType, f.Deferrable, f.Enforced)
		total += int64(len(f.Columns))*24 + int64(len(f.RefColumns))*16
	}
	for _, c := range rel.Checks {
		add(c.Name, c.Expr, c.ExprNorm, c.Enforced)
	}
	for _, i := range rel.Indexes {
		add(i.Name, i.Method, i.Predicate, i.PredicateNorm, i.Definition)
		total += int64(len(i.Columns)) * 24
	}
	for _, c := range rel.Coverage {
		add(c.Aspect, string(c.Status), c.Reason)
	}
	return total
}

func invalid(op, message string) error {
	return core.NewError(core.ErrInvalid, op, message, nil)
}

// wrapCapture 统一捕获侧错误：先判取消/超时，再保留驱动分类，并确保文案已脱敏。
func wrapCapture(ctx context.Context, err error, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled {
		return core.NewError(core.ErrCanceled, "schemacmp.capture", "快照采集已取消，未生成快照", err)
	}
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
		return core.NewError(core.ErrTimeout, "schemacmp.capture", "快照采集超时，未生成快照", err)
	}
	var ce *core.Error
	if errors.As(err, &ce) {
		return core.NewError(ce.Kind, ce.Op, core.Scrub(ce.Message, secrets), err)
	}
	return core.NewError(core.ErrInternal, "schemacmp.capture", core.Scrub(err.Error(), secrets), err)
}
