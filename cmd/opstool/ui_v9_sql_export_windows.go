package main

// ui_v9_sql_export_windows.go · V905 CSV 导出进度/取消/终态 的 UI 层可测判定。
//
// export 服务本身在 internal/core/export（BOM/顺序/取消清理/Progress 已由 export_test 覆盖）。
// 本文件提供 UI 层轻量状态机，便于对“可用进度/未知进度/停止中/成功/失败”做可重复回归，
// 并约束“取消只作用于本次导出”“未完成重复点击不重启 SQL”（共享 ops 接线由 Codex）。

// exportPhase 表示导出的 UI 阶段。
type exportPhase int

const (
	exportIdle     exportPhase = iota
	exportRunning              // 正在导出（可带已知/未知进度）
	exportCanceling            // 已请求取消，等待终态
	exportDone                 // 成功
	exportFailed               // 失败
	exportCanceled             // 已取消
)

// exportProgress 是 UI 进度快照。
type exportProgress struct {
	phase      exportPhase
	rowsTotal  int64 // <0 表示未知
	rowsWritten int64
	runID      string // 发起导出的结果快照身份
}

// exportProgressLabel 返回进度文案：已知进度显示百分比，未知显示“导出中…”，停止中显示“正在取消…”。
func exportProgressLabel(p exportProgress) string {
	switch p.phase {
	case exportRunning:
		if p.rowsTotal > 0 {
			pct := int64(0)
			if p.rowsWritten > 0 {
				pct = p.rowsWritten * 100 / p.rowsTotal
			}
			return "正在导出 " + itoaI64(pct) + "%"
		}
		return "正在导出…"
	case exportCanceling:
		return "正在取消导出…"
	case exportDone:
		return "已导出"
	case exportFailed:
		return "导出失败"
	case exportCanceled:
		return "已取消导出"
	}
	return ""
}

// exportAcceptProgress 判定是否应把一次进度事件合并应用（避免空重绘/迟到）。
// - 仅接受与当前 runID 匹配的事件；
// - 已进入终态（Done/Failed/Canceled）后不再接受进度（防止回调覆盖终态）。
func exportAcceptProgress(cur exportProgress, evRunID string, evRowsWritten int64) bool {
	if cur.runID != evRunID {
		return false
	}
	switch cur.phase {
	case exportRunning, exportCanceling:
		return true
	}
	return false
}

// exportCanIgnoreCancel 判定一次取消请求是否属于“本次导出”（只有 Running/Canceling 可取消）。
func exportCanIgnoreCancel(p exportProgress) bool {
	return p.phase != exportRunning && p.phase != exportCanceling
}

// exportReclickAction 判定“导出按钮再次点击”在未完成时的行为：
// 未完成（Running/Canceling）时点击=请求取消本次（不重启 SQL，不新建导出）；否则可开始新导出。
func exportReclickAction(p exportProgress) (cancelCurrent bool, startNew bool) {
	switch p.phase {
	case exportRunning, exportCanceling:
		return true, false // 取消本次，不重启
	default:
		return false, true // 空闲/终态 → 可开始新导出
	}
}

// itoaI64 int64→string（避免额外依赖）。
func itoaI64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
