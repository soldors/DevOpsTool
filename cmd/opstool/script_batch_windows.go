package main

// script_batch_windows.go · 外部 SQL 文件分批执行与消息反馈。

import (
	"fmt"
	"strings"

	"opstool/internal/core/sqltext"
)

type scriptBatchState struct {
	batches     []string
	idx         int
	stopOnError bool
	title       string
}

func (d *nativeWindow) startScriptBatch(s *session, batches []string, script string, stopOnError bool, title string) {
	if s == nil {
		return
	}
	if len(batches) == 0 {
		d.setToast("脚本为空")
		return
	}
	s.batchLog = nil
	s.batchRun = &scriptBatchState{batches: batches, stopOnError: stopOnError, title: title}
	// 编辑器保留完整脚本，结果区逐批反馈。
	s.text = script
	s.batchLog = append(s.batchLog, fmt.Sprintf("[准备] 共 %d 批 · 遇错立即停止=%v", len(batches), stopOnError))
	d.runNextBatch(s)
}

// beginScriptBatchStrict 先逐条执行只读策略闸门，再开始批次。返回 false 表示
// 有语句被拦截，批次不启动。
func (d *nativeWindow) beginScriptBatchStrict(s *session, batches []string, script string, stopOnError bool, title string) bool {
	if s == nil {
		return false
	}
	if len(batches) == 0 {
		d.setToast("脚本为空")
		return false
	}
	dialect := d.executionDialect(s)
	for i, statement := range batches {
		if d.batchStatementBlocked(s, i, statement, dialect) {
			return false
		}
	}
	d.startScriptBatch(s, batches, script, stopOnError, title)
	return true
}

// batchStatementBlocked 在批次层统一用只读策略裁决：命中写风险且当前策略非
// PolicyWritable 时记录第 k 条拦截并返回 true。
func (d *nativeWindow) batchStatementBlocked(s *session, index int, statement, dialect string) bool {
	write, reason := sqltext.ClassifySQLWriteRisk(statement, dialect)
	if !write {
		return false
	}
	policy := d.readOnlyPolicyForSession(s)
	if policy == PolicyWritable {
		return false
	}
	message := policyDeniedMessage(policy)
	if strings.TrimSpace(reason) != "" {
		message = message + "（" + reason + "）"
	}
	if s != nil {
		total := index + 1
		if s.batchRun != nil {
			total = len(s.batchRun.batches)
		}
		s.batchLog = append(s.batchLog, fmt.Sprintf("[批次 %d/%d] 已拦截 · %s", index+1, total, message))
	}
	d.setToast(fmt.Sprintf("第 %d 条语句被只读策略拦截：%s", index+1, message))
	d.invalidate()
	return true
}

// runNextBatch 在批次层对每条语句强制只读策略闸门，然后逐条下发。
func (d *nativeWindow) runNextBatch(s *session) {
	run := s.batchRun
	if run == nil {
		return
	}
	if run.idx >= len(run.batches) {
		s.batchLog = append(s.batchLog, "[完成] 全部批次执行完毕")
		s.batchRun = nil
		d.invalidate()
		return
	}
	dialect := d.executionDialect(s)
	for run.idx < len(run.batches) {
		statement := run.batches[run.idx]
		if d.batchStatementBlocked(s, run.idx, statement, dialect) {
			s.batchRun = nil
			d.invalidate()
			return
		}
		break
	}
	run.idx++
	s.batchLog = append(s.batchLog, fmt.Sprintf("[批次 %d/%d] 开始执行…", run.idx, len(run.batches)))
	d.invalidate()
	statement := run.batches[run.idx-1]
	previousRunID := s.runID
	d.submitLiveQuery(s, statement)
	if s.runID != "" && s.runID != previousRunID {
		d.beginSQLHistory(s, statement)
	}
}

func (d *nativeWindow) advanceScriptBatch(sessionID int, status status, message string) {
	for _, s := range d.app.sessions {
		if s.id != sessionID || s.batchRun == nil {
			continue
		}
		run := s.batchRun
		rows, ms := 0, int64(0)
		if s.result != nil {
			rows, ms = s.result.eivedRows, s.result.elapsed.Milliseconds()
		}
		switch status {
		case statusDone:
			s.batchLog = append(s.batchLog, fmt.Sprintf("[批次 %d/%d] 成功 · 影响/返回 %d 行 · %dms", run.idx, len(run.batches), rows, ms))
			s.batchRun = nil
			run.idx++
			s.batchRun = run
			d.runNextBatch(s)
		default:
			detail := strings.TrimSpace(message)
			if detail == "" && s.result != nil {
				detail = s.result.message
			}
			s.batchLog = append(s.batchLog, fmt.Sprintf("[批次 %d/%d] 失败 · %s", run.idx, len(run.batches), detail))
			if run.stopOnError {
				s.batchLog = append(s.batchLog, "[中止] 遇错立即停止，后续批次未执行")
				s.batchRun = nil
			} else {
				s.batchRun = nil
				run.idx++
				s.batchRun = run
				d.runNextBatch(s)
			}
			d.invalidate()
		}
		return
	}
}
