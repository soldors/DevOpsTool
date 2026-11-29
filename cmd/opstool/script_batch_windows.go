package main

// script_batch_windows.go · 外部 SQL 文件分批执行与消息反馈。

import (
	"fmt"
	"strings"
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
	run.idx++
	s.batchLog = append(s.batchLog, fmt.Sprintf("[批次 %d/%d] 开始执行…", run.idx, len(run.batches)))
	d.invalidate()
	d.submitLiveQuery(s, run.batches[run.idx-1])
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
