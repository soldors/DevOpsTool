package main

// ct_apply_windows.go · 新建表设计器：应用变更（沿用既有确认/只读/审计/执行链）。
//
// 规则：
//   - 只读目标：允许设计、预览、复制与打开到 SQL 标签；不直接执行。
//   - 多语句计划或方言无验证过的执行路径：引导到 SQL 标签审阅执行。
//   - 直接应用前复核：目标仍存在、方言未变、本次确认的 SQL 与当前计划一致。
//   - 成功后只刷新目标库/Schema 下的「表」分类。

import (
	"fmt"
	"strings"

	"opstool/internal/core/browse"
)

// ctIsTableCategory 判断节点是否为「表」分类文件夹。
func ctIsTableCategory(n *explorerNode) bool {
	if n == nil {
		return false
	}
	if n.request.Kind == browse.ExplorerTable && n.entry.Kind == "" {
		return true
	}
	return n.label == "表" || n.label == "Tables"
}

// ctRefreshTableCategory 只刷新目标库/Schema 的表分类（不刷新整棵树）。
func (d *nativeWindow) ctRefreshTableCategory(s *session, draft *ctDraft) {
	if s == nil || draft == nil {
		return
	}
	node := s.explorer.nodes[draft.Target.NodeID]
	if node == nil {
		return
	}
	if ctIsTableCategory(node) {
		d.loadExplorer(s, node, 0, "")
		return
	}
	for _, key := range node.children {
		if child := s.explorer.nodes[key]; ctIsTableCategory(child) {
			d.loadExplorer(s, child, 0, "")
			return
		}
	}
}

// ctApplyDecision 是"应用变更"的路由决策（纯函数，便于回归测试）。
type ctApplyDecision struct {
	Kind   string // issues / target / sql-tab / confirm
	Reason string
}

// ctDecideApply 依据草稿与目标复核结果决定如何应用。
func ctDecideApply(draft *ctDraft, targetErr error) ctApplyDecision {
	plan := ctBuildPlan(draft)
	if len(plan.Issues) > 0 {
		return ctApplyDecision{Kind: "issues", Reason: fmt.Sprintf("请先修正 %d 个问题", len(plan.Issues))}
	}
	if targetErr != nil {
		return ctApplyDecision{Kind: "target", Reason: "目标复核失败：" + targetErr.Error()}
	}
	if draft.Target.ReadOnly {
		return ctApplyDecision{Kind: "sql-tab", Reason: "只读目标：已生成 SQL 草稿，请在具备写权限的环境审阅执行"}
	}
	if plan.HasConflict {
		return ctApplyDecision{Kind: "conflict",
			Reason: "目标库已存在同名表「" + draft.TableName + "」：不会默认覆盖，请改名或先删除旧表"}
	}
	if plan.ApplyBlocked != "" {
		return ctApplyDecision{Kind: "sql-tab", Reason: plan.ApplyBlocked}
	}
	return ctApplyDecision{Kind: "confirm"}
}

// ctApplyPlan 处理「应用变更」：确认 → 复核 → 走既有执行链。
func (d *nativeWindow) ctApplyPlan(s *session) {
	draft := s.ct
	if draft == nil {
		return
	}
	draft.Conflict = d.ctNameConflict(s, draft)
	plan := ctBuildPlan(draft)
	decision := ctDecideApply(draft, d.ctTargetStillValid(draft))
	switch decision.Kind {
	case "issues":
		d.setToast(decision.Reason)
		return
	case "target":
		d.setToast(decision.Reason)
		return
	case "conflict":
		d.ctOpenPlanInSQLTab(s, true)
		d.setToast(decision.Reason)
		return
	case "sql-tab":
		if len(plan.Issues) == 0 {
			d.ctOpenPlanInSQLTab(s, true)
		}
		d.setToast(decision.Reason)
		return
	}
	// 权限复核：执行前按当前策略重新判定，不只依赖打开时的冻结值。
	if d.executionTargetReadOnly(s, draft.Target.ReadOnly) {
		d.ctOpenPlanInSQLTab(s, true)
		d.setToast(policyDeniedMessage(d.readOnlyPolicyForSession(s)))
		return
	}
	confirmedSQL := plan.ctPlanSQL()
	title := "应用建表计划"
	subtitle := fmt.Sprintf("%s / %s / %s · %s", draft.Target.AssetName, draft.Target.Database,
		draft.Target.Schema, ctCapsFor(draft.Target.Dialect).Display)
	d.showModal(modalInput, title, subtitle, draft.TableName, "", false, confirmedSQL, "", "应用变更",
		func(value string, _ bool) {
			// 复核：目标仍有效，且计划与确认时完全一致（防"确认后被改"）。
			if err := d.ctTargetStillValid(draft); err != nil {
				d.setToast("目标复核失败：" + err.Error())
				return
			}
			if d.ctSession() != s || s.ct != draft || strings.TrimSpace(value) != draft.TableName || d.executionTargetReadOnly(s, draft.Target.ReadOnly) {
				d.setToast("设计页、表名或只读状态已变化，请重新确认")
				return
			}
			again := ctBuildPlan(draft)
			if len(again.Issues) > 0 || again.ApplyBlocked != "" {
				d.setToast("计划已变化或不再可应用，请重新确认")
				return
			}
			if again.ctPlanSQL() != confirmedSQL {
				d.setToast("计划在确认后发生变化，请重新审阅")
				return
			}
			// 确认期间目标库可能新增了同名表：执行前最后一道检查，绝不覆盖。
			if d.ctNameConflict(s, draft) {
				d.setToast("目标库已出现同名表「" + draft.TableName + "」，已取消执行")
				return
			}
			d.ctExecuteConfirmedPlan(s, draft, again, strings.TrimSpace(value))
		})
}

// ctExecuteConfirmedPlan 在当前标签上执行已确认的单语句计划，并登记目录刷新。
func (d *nativeWindow) ctExecuteConfirmedPlan(s *session, draft *ctDraft, plan ctDDLPlan, tableName string) {
	if d.live == nil || d.live.queries == nil {
		d.setToast("演示模式已生成 SQL 草稿")
		return
	}
	if d.ctNameConflict(s, draft) {
		d.setToast("目标库已存在同名表「" + draft.TableName + "」，已取消执行")
		return
	}
	sql := plan.ctPlanSQL()
	if len(plan.Statements) != 1 {
		d.setToast("多语句计划请到 SQL 标签逐条执行")
		return
	}
	// 复用维护链：新建 SQL 标签 → runCurrent（只读/审批/审计均沿用）。
	node := s.explorer.nodes[draft.Target.NodeID]
	if node == nil {
		node = &explorerNode{id: draft.Target.NodeID, asset: draft.Target.AssetID,
			entry: browse.ExplorerEntry{Database: draft.Target.Database, Schema: draft.Target.Schema}}
	}
	target := d.newExplorerQuerySchema(draft.Target.AssetID, draft.Target.Database, draft.Target.Schema,
		firstNonEmptyStr(tableName, draft.TableName)+"_create", sql+"\n")
	if target == nil {
		d.setToast("无法创建执行标签")
		return
	}
	target.savedHash = sessionTextHash(target.text)
	target.savedEmpty = false
	d.runCurrent()
	if target.runID == "" {
		d.setToast("已生成 SQL 草稿（未执行）")
		return
	}
	target.maintenance = &maintenanceRun{runID: target.runID, title: "新建表 " + draft.TableName,
		refresh: d.ctTableCategoryRefreshID(s, draft)}
	d.setToast("已提交建表：" + draft.TableName)
}

// ctNameConflict 判断目标库/Schema 下是否已存在同名表（基于已加载的对象树）。
// 只做保守判断：能确认存在同名表时返回 true，绝不因为"没看到"而误判为冲突。
func (d *nativeWindow) ctNameConflict(s *session, draft *ctDraft) bool {
	if s == nil || draft == nil {
		return false
	}
	name := strings.TrimSpace(draft.TableName)
	if name == "" {
		return false
	}
	for _, n := range s.explorer.nodes {
		if n == nil || n.entry.Kind != browse.ExplorerTable {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(n.entry.Name), name) {
			continue
		}
		if draft.Target.Schema != "" && n.entry.Schema != "" &&
			!strings.EqualFold(n.entry.Schema, draft.Target.Schema) {
			continue
		}
		return true
	}
	return false
}

// ctTableCategoryRefreshID 返回目标库/Schema 下「表」分类的节点 id（成功后就刷新它）。
func (d *nativeWindow) ctTableCategoryRefreshID(s *session, draft *ctDraft) string {
	if s == nil || draft == nil {
		return ""
	}
	node := s.explorer.nodes[draft.Target.NodeID]
	if node == nil {
		return draft.Target.NodeID
	}
	if ctIsTableCategory(node) {
		return node.id
	}
	for _, key := range node.children {
		if child := s.explorer.nodes[key]; ctIsTableCategory(child) {
			return child.id
		}
	}
	return draft.Target.NodeID
}
