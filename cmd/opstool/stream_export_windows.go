package main

// stream_export_windows.go · 结果集「全量流式导出 CSV」后台任务（Per-Tab 隔离 + 进度徽章 + 取消）。

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	corexport "opstool/internal/core/export"
	"opstool/internal/core/sqlident"
)

// streamExportState 是一个标签的全量导出任务状态（每标签至多 1 个）。
type streamExportState struct {
	// rows/bytes 必须位于结构体最前，保证 386 上 8 字节对齐（sync/atomic 的
	// 64 位原始原子操作在 32 位下要求目标地址自然对齐，否则运行时 panic）。
	rows     int64
	bytes    int64
	active   bool
	cancel   context.CancelFunc
	started  time.Time
	path     string
	stage    string // 进度阶段文案（如 "流式导出中"）
	runToken int64  // 防陈旧回写
}

// streamCancelToken 全局递增，用于丢弃已作废任务的回写。
var streamCancelToken int64

// streamExportStart 开始全量流式导出（后台 goroutine）。
func (d *nativeWindow) streamExportStart(s *session) {
	if d == nil || s == nil || d.live == nil {
		d.setToast("连接服务未就绪，无法流式导出")
		return
	}
	if s.streamExport != nil && s.streamExport.active {
		d.setToast("当前标签已有一个导出任务在进行")
		return
	}
	sqlText := strings.TrimSpace(s.executedSQL)
	dialect := ""
	if rec, ok := d.live.assets.Get(core.AssetID(s.assetID)); ok {
		dialect = sqlident.Normalize(string(rec.Target().Driver))
	}
	// 写语句零重放硬门禁。
	if err := corexport.ValidateStreamExportSQL(sqlText, dialect); err != nil {
		d.setToast(err.Error())
		return
	}
	// 选保存路径。
	path := d.saveFileDialog("全量导出 CSV", "查询结果全量.csv")
	if d.closed || path == "" {
		return
	}
	if !strings.HasSuffix(strings.ToLower(path), ".csv") {
		path += ".csv"
	}
	target, ok := d.liveSQLTarget(s)
	if !ok {
		d.setToast("请先绑定在线数据库连接")
		return
	}
	// Replaying a result for export always uses a read-only connection.
	target.ReadOnly = true
	secrets, err := d.live.creds.Resolve(context.Background(), target.CredentialRef)
	if err != nil {
		d.setToast("无法读取连接凭据：" + err.Error())
		return
	}
	baseCtx := d.live.ctx
	ctx, cancel := context.WithCancel(baseCtx)
	token := atomic.AddInt64(&streamCancelToken, 1)
	sid := s.id
	st := &streamExportState{active: true, cancel: cancel, started: time.Now(), path: path,
		stage: "流式导出中", runToken: token}
	s.streamExport = st
	d.renderStreamBadgeStart(sid)

	source := func(onRow func(cols []string, row []string) error) (int, error) {
		return d.streamQueryDialect(ctx, target, secrets, sqlText, onRow)
	}
	go func() {
		var lastUI = time.Now()
		progress := func(rows, bytes int64) {
			atomic.StoreInt64(&st.rows, rows)
			atomic.StoreInt64(&st.bytes, bytes)
			if time.Since(lastUI) >= 200*time.Millisecond {
				lastUI = time.Now()
				d.postToUI(func() {
					if d.streamExportValid(sid, st) {
						d.invalidate()
					}
				})
			}
		}
		res, runErr := corexport.StreamExportCSV(ctx, path, source,
			corexport.StreamExportOptions{IncludeHeader: true, Progress: progress, ProgressEvery: 200 * time.Millisecond})
		d.postToUI(func() {
			if !d.streamExportValid(sid, st) {
				// 标签已销毁/切换或任务作废旧：仅清理，绝不 panic。
				return
			}
			sess := d.streamSessionByID(sid)
			if runErr != nil {
				if sess != nil {
					sess.streamExport = nil
				}
				if ctx.Err() != nil {
					d.setToast("已取消全量导出")
				} else {
					d.setToast("全量导出失败：" + runErr.Error())
				}
				d.invalidate()
				return
			}
			if sess != nil {
				sess.streamExport = nil
			}
			d.appendStreamExportMessage(sess, res)
			d.setToast(fmt.Sprintf("全量导出完成：共 %s 行 (%.1f MB)", commaInt(res.Rows), float64(res.Bytes)/1024.0/1024.0))
			d.invalidate()
		})
	}()
}

// streamQueryDialect 复用四方言 StreamQuery（含 Oracle withOracleSchema），不新建连接池。
func (d *nativeWindow) streamQueryDialect(ctx context.Context, target core.Target, secrets core.Secrets,
	sqlText string, fn func(cols []string, row []string) error) (int, error) {
	switch target.Driver {
	case core.DriverMSSQL:
		a := mssql.New()
		defer a.Close()
		return a.StreamQuery(ctx, target, secrets, sqlText, fn)
	case core.DriverMySQL:
		a := mysql.New()
		return a.StreamQuery(ctx, target, secrets, sqlText, fn)
	case core.DriverOracle:
		a := oracle.New()
		return a.StreamQuery(ctx, target, secrets, sqlText, fn)
	default:
		a := postgres.New()
		defer func() { _ = a.Close(context.Background()) }()
		return a.StreamQuery(ctx, target, secrets, sqlText, fn)
	}
}

func (d *nativeWindow) streamExportValid(sid int, st *streamExportState) bool {
	if d.closed {
		return false
	}
	sess := d.streamSessionByID(sid)
	if sess == nil || sess.streamExport != st || !st.active {
		return false
	}
	return true
}

func (d *nativeWindow) streamSessionByID(sid int) *session {
	for _, s := range d.app.sessions {
		if s.id == sid {
			return s
		}
	}
	return nil
}

// streamExportCancel 取消发起标签的导出任务。
func (d *nativeWindow) streamExportCancel(s *session) {
	if s == nil || s.streamExport == nil {
		return
	}
	st := s.streamExport
	if st.cancel != nil {
		st.cancel()
	}
	st.active = false
	s.streamExport = nil
	// 清理可能残留的 .part。
	go func() { _ = removePartFile(st.path) }()
	d.setToast("已取消全量导出")
	d.invalidate()
}

// streamExportOnCloseTab 标签关闭时安全取消并清理 .part，绝不向已销毁窗口发消息。
func (d *nativeWindow) streamExportOnCloseTab(s *session) {
	if s == nil || s.streamExport == nil {
		return
	}
	st := s.streamExport
	if st.cancel != nil {
		st.cancel()
	}
	st.active = false
	s.streamExport = nil
	go func() { _ = removePartFile(st.path) }()
}

// appendStreamExportMessage 把导出结果写入「消息」页签。
func (d *nativeWindow) appendStreamExportMessage(s *session, res corexport.StreamExportResult) {
	if s == nil {
		return
	}
	line := fmt.Sprintf("全量导出完成：%s · 共 %s 行 · %.1f MB · 耗时 %d ms", res.Path,
		commaInt(res.Rows), float64(res.Bytes)/1024.0/1024.0, res.Duration.Milliseconds())
	s.batchLog = append(s.batchLog, line)
}

// renderStreamBadgeStart 让结果区立即重绘以显示徽章。
func (d *nativeWindow) renderStreamBadgeStart(sid int) {
	if d.app.currentSession() != nil && d.app.currentSession().id == sid {
		d.invalidate()
	}
}

// commaInt 千分位整数。
func commaInt(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// removePartFile 删除 .part 临时文件（忽略不存在）。
func removePartFile(path string) error {
	if path == "" {
		return nil
	}
	err := os.Remove(path + ".part")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
