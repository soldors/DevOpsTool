package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"

	"example.org/loganalyzer/internal/logdata"
	"example.org/loganalyzer/internal/settings"
)

const (
	cmdOpen host.CommandID = iota + 1
	cmdSearch
	cmdClearFilter
	cmdLevel
	cmdLevelAll
	cmdLevelDebug
	cmdLevelInfo
	cmdLevelWarn
	cmdLevelError
	cmdLevelFatal
	cmdLevelUnknown
	cmdPrevPage
	cmdNextPage
	cmdExportRaw
	cmdExportCSV
	cmdCancelExport
	cmdRetry
	cmdTheme
	cmdSettings
	cmdMore
	cmdTable
	cmdDetailScroll
	cmdToggleCase
	cmdSettingsClose
	cmdSettingsApply
	cmdSettingsDefaults
	cmdSettingsLight
	cmdSettingsDark
	cmdSettingsPage50
	cmdSettingsPage100
	cmdSettingsPage200
	cmdSettingsPage500
	cmdSettingsCase
	cmdDismissNotice
)

const (
	idToolbar       = 0x5101
	idSearch        = 0x5102
	idCase          = 0x5103
	idLevel         = 0x5104
	idClear         = 0x5105
	idTable         = 0x5106
	idDetail        = 0x5107
	idDetailScroll  = 0x5108
	idPager         = 0x5109
	idContent       = 0x510A
	idBanner        = 0x510B
	idSettingsOpen  = 0x510C
	idSettingsPanel = 0x510D
	idSearchBtn     = 0x510E
)

const (
	appTitle       = "本地日志分析器"
	defaultWindowW = 1040
	defaultWindowH = 700
	minWindowW     = 480
	minWindowH     = 360
)

var logColumns = []widget.Column{
	{Key: 1, Label: "行", Width: 78, Align: gfx.AlignRight, Muted: true},
	{Key: 2, Label: "等级", Width: 72, Align: gfx.AlignLeft},
	{Key: 3, Label: "内容预览", Width: 0, Align: gfx.AlignLeft},
}

// lineRows exposes only the current page snapshot to the virtual Table. The
// Table's visible-row hit registry stays tiny even for a million-line file.
type lineRows struct {
	lines []logdata.Line
	page  int
}

func (r lineRows) RowKey(i int) uint64 {
	if i < 0 || i >= len(r.lines) {
		return 0
	}
	return uint64(r.lines[i].Number)
}

func (r lineRows) CellText(i int, col uint64) string {
	if i < 0 || i >= len(r.lines) {
		return ""
	}
	l := r.lines[i]
	switch col {
	case 1:
		return fmt.Sprintf("%d", l.Number)
	case 2:
		return l.Level.String()
	case 3:
		if l.Truncated {
			return l.Text + " …（超长行，详情/导出保留完整内容）"
		}
		return l.Text
	}
	return ""
}

// app is the sole View for one analyzer window. Field access is on the UI
// thread except immutable values captured by workers before they are started.
type app struct {
	w             *host.Window
	settingsPath  string
	settings      settings.Settings
	settingsDraft settings.Settings
	settingsOpen  bool
	settingsError string
	startupNotice string

	source      *logdata.Source
	filePath    string
	fileName    string
	fileErr     string
	fileChanged bool
	fileGen     uint64

	indexCancel  context.CancelFunc
	indexLoading bool
	indexDone    bool
	indexLines   int64
	indexErr     string

	searchEdit  host.Edit
	matchCase   bool
	levelFilter logdata.LevelFilter

	appliedQuery   logdata.Query
	filter         *logdata.FilterIndex
	filterScanning bool
	scanScanned    int64
	scanMatches    int64
	scanPartial    bool
	filterErr      string

	viewCancel  context.CancelFunc
	viewGen     uint64
	page        int
	pageSize    int
	pageLoading bool
	pageErr     string
	lines       []logdata.Line
	totalItems  int
	totalKnown  bool

	selectedLine     int64
	selectedLineData logdata.Line
	hasSelection     bool

	exportCancel    context.CancelFunc
	exportBusy      bool
	exportCanceling bool
	exportGen       uint64
	exportFormat    logdata.ExportFormat
	exportProgress  logdata.ExportProgress
	exportMsg       string
	exportDanger    bool

	closed        bool
	resourcesOnce sync.Once
	shutdownDone  chan struct{}
	workers       sync.WaitGroup

	table        widget.Table
	toolbar      widget.Toolbar
	pager        widget.Pager
	detailScroll widget.ScrollView
	feedback     widget.Feedback
	boxes        []gfx.Rect
	toolBuf      []widget.Tool
	paintCellFn  func(*host.Frame, widget.TableCell) bool
	wheel        int
	wheelStep    int32

	detailValid   bool
	detailKey     int64
	detailWidth   int32
	detailDPI     int32
	detailTextLen int
	detailMeta    string
	detailWarn1   string
	detailWarn2   string
	detailBody    string
	detailMetaH   int32
	detailWarn1H  int32
	detailWarn2H  int32
	detailBodyH   int32
	detailEmpty   bool

	// Geometry recorded by the last Draw for wheel routing and tests.
	lastToolbarRect gfx.Rect
	lastSearchRect  gfx.Rect
	lastTableRect   gfx.Rect
	lastDetailRect  gfx.Rect
	lastPagerRect   gfx.Rect
	lastContentRect gfx.Rect
}

func defaultSettingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "WinUILogAnalyzer", "settings.json")
}

func newApp(settingsPath string) *app {
	s, err := settings.Load(settingsPath)
	a := &app{
		settingsPath:  settingsPath,
		settings:      s,
		settingsDraft: s,
		page:          1,
		pageSize:      s.PageSize,
		matchCase:     s.MatchCase,
		levelFilter:   logdata.FilterAll,
		shutdownDone:  make(chan struct{}),
	}
	a.searchEdit = host.Edit{
		Placeholder: "搜索全文（回车应用）",
		Submit:      cmdSearch,
		Navigate:    true,
	}
	a.paintCellFn = a.paintCell
	if err != nil {
		a.startupNotice = "设置文件损坏或不可读，已使用默认设置"
	}
	return a
}

func openMainWindow(h *host.App, a *app) (*host.Window, error) {
	return openMainWindowSized(h, a, defaultWindowW, defaultWindowH)
}

func openMainWindowSized(h *host.App, a *app, width, height int32) (*host.Window, error) {
	w, err := h.Open(host.Options{
		Title:     appTitle,
		Width:     width,
		Height:    height,
		MinWidth:  minWindowW,
		MinHeight: minWindowH,
		Theme:     gfx.DefaultTheme(a.settings.Dark()),
	}, a)
	if err != nil {
		return nil, err
	}
	a.w = w
	// Programmatic Window.Close bypasses CanClose; Done closes after the HWND
	// is destroyed and releases the file even in that path.
	go func() {
		<-w.Done()
		a.shutdown()
	}()
	return w, nil
}

// CanClose is the user-initiated close hook (caption X / Alt+F4).
func (a *app) CanClose(*host.Window) bool {
	a.shutdown()
	return true
}

func (a *app) shutdown() {
	a.resourcesOnce.Do(func() {
		a.closed = true
		a.cancelIndex()
		a.cancelView()
		a.cancelExport()
		if a.source != nil {
			_ = a.source.Close()
			a.source = nil
		}
		close(a.shutdownDone)
	})
}

func (a *app) waitWorkers(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		a.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (a *app) cancelIndex() {
	if a.indexCancel != nil {
		a.indexCancel()
		a.indexCancel = nil
	}
}

func (a *app) cancelView() {
	if a.viewCancel != nil {
		a.viewCancel()
		a.viewCancel = nil
	}
}

func (a *app) cancelExport() {
	if a.exportCancel != nil {
		a.exportCancel()
		a.exportCancel = nil
	}
}

func (a *app) postProgress(fn func()) {
	if a.w == nil || fn == nil {
		return
	}
	_ = a.w.Post(fn)
}

// postFinal reliably delivers a terminal worker result. It retries a full
// queue until the window is gone, then exits instead of blocking a worker on a
// closed window. Generation checks live inside the posted callback.
func (a *app) postFinal(fn func()) {
	if a.w == nil || fn == nil {
		return
	}
	for !a.w.Post(fn) {
		select {
		case <-a.w.Done():
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (a *app) currentQuery() logdata.Query {
	return logdata.Query{Text: a.searchEdit.Value, MatchCase: a.matchCase, Level: a.levelFilter}
}

func describeOpenError(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "无法打开：没有读取权限"
	case errors.Is(err, os.ErrNotExist):
		return "无法打开：文件不存在"
	default:
		return "无法打开：不是普通文件或读取失败"
	}
}

func describeReadError(err error) string {
	switch {
	case errors.Is(err, logdata.ErrFileChanged):
		return "文件在读取期间发生变化，请重新打开"
	case errors.Is(err, os.ErrPermission):
		return "读取失败：权限不足或文件被占用"
	case errors.Is(err, logdata.ErrClosed):
		return "读取失败：文件已关闭"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "操作已取消"
	default:
		return "读取失败，请稍后重试"
	}
}

func (a *app) handleOpenError(w *host.Window, path string, err error) {
	msg := describeOpenError(err)
	if a.source == nil {
		a.filePath = path
		a.fileName = filepath.Base(path)
		a.fileErr = msg
	} else {
		a.feedback.Toast(w, msg, true)
	}
	w.Invalidate()
}

// openPath opens a real file read-only. The file dialog is the only place the
// user selects a path; tests and smoke call this directly with synthetic files.
func (a *app) openPath(w *host.Window, path string) {
	src, err := logdata.Open(path, logdata.Options{
		PageSize:     a.settings.PageSize,
		PreviewLimit: logdata.DefaultPreviewLimit,
		CacheLimit:   logdata.DefaultCacheLimit,
		IndexStride:  logdata.DefaultIndexStride,
	})
	if err != nil {
		a.handleOpenError(w, path, err)
		return
	}
	a.setSource(w, src, path)
}

func (a *app) stopActiveTasks() {
	a.cancelIndex()
	a.cancelView()
	a.cancelExport()
	if a.source != nil {
		_ = a.source.Close()
		a.source = nil
	}
	a.indexLoading, a.indexDone = false, false
	a.pageLoading, a.filterScanning = false, false
	a.exportBusy, a.exportCanceling = false, false
	a.exportCancel = nil
	a.indexCancel, a.viewCancel = nil, nil
}

// setSource adopts an already opened read-only Source, cancels every task from
// the previous file and starts a fresh index and view query. It exists so
// tests can inject virtual backends without touching the filesystem.
func (a *app) setSource(w *host.Window, src *logdata.Source, path string) {
	if a.closed {
		_ = src.Close()
		return
	}
	a.stopActiveTasks()
	a.fileGen++
	a.viewGen++
	a.exportGen++
	fg := a.fileGen
	a.source = src
	a.filePath = path
	a.fileName = filepath.Base(path)
	if a.fileName == "." || a.fileName == string(filepath.Separator) {
		a.fileName = "日志文件"
	}
	a.fileErr = ""
	a.fileChanged = false
	a.indexLoading, a.indexDone = true, false
	a.indexLines = 0
	a.indexErr = ""
	a.appliedQuery = a.currentQuery()
	a.filter = nil
	a.filterScanning = false
	a.scanScanned, a.scanMatches, a.scanPartial = 0, 0, false
	a.filterErr = ""
	a.page = 1
	a.totalItems = 0
	a.totalKnown = false
	a.lines = nil
	a.pageLoading = true
	a.pageErr = ""
	a.table.Offset = 0
	a.table.Selected = 0
	a.detailScroll.Offset = 0
	a.hasSelection = false
	a.selectedLine = 0
	a.exportMsg, a.exportDanger = "", false
	a.startIndex(w, src, fg)
	a.beginQuery(w, a.currentQuery())
	w.Invalidate()
}

func (a *app) startIndex(w *host.Window, src *logdata.Source, fg uint64) {
	a.cancelIndex()
	ctx, cancel := context.WithCancel(context.Background())
	a.indexCancel = cancel
	a.indexLoading = true
	a.indexDone = false
	a.indexErr = ""
	a.indexLines = 0
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		var lastPost time.Time
		err := src.BuildIndex(ctx, func(lines int64) {
			if lines == 0 {
				return
			}
			now := time.Now()
			if now.Sub(lastPost) < 80*time.Millisecond {
				return
			}
			lastPost = now
			a.postProgress(func() {
				if a.closed || a.fileGen != fg || a.source != src {
					return
				}
				a.indexLines = lines
				a.w.Invalidate()
			})
		})
		if ctx.Err() != nil {
			return
		}
		a.postFinal(func() {
			if a.closed || a.fileGen != fg || a.source != src {
				return
			}
			a.indexLoading = false
			if err != nil {
				a.indexErr = describeReadError(err)
				if errors.Is(err, logdata.ErrFileChanged) {
					a.fileChanged = true
				}
			} else {
				a.indexDone = true
				st := src.IndexStats()
				a.indexLines = st.Lines
				if a.appliedQuery.IsEmpty() && a.filter == nil {
					a.totalItems = clampInt(st.Lines)
					a.totalKnown = true
				}
			}
			a.w.Invalidate()
		})
	}()
}

func clampInt(v int64) int {
	if v < 0 {
		return 0
	}
	maxInt := int64(^uint(0) >> 1)
	if v > maxInt {
		return int(maxInt)
	}
	return int(v)
}

func (a *app) pageCountFor(total int) int {
	if total <= 0 {
		return 1
	}
	ps := a.pageSize
	if ps <= 0 {
		ps = settings.DefaultPage
	}
	return 1 + (total-1)/ps
}

func (a *app) maxPage() int {
	if a.appliedQuery.IsEmpty() {
		return a.pageCountFor(a.totalItems)
	}
	if a.filter != nil {
		return max(1, a.filter.PageCount())
	}
	return 1
}

func (a *app) applySelectionAfterPage() {
	a.table.Offset = 0
	a.detailScroll.Offset = 0
	a.table.Selected = 0
	a.hasSelection = false
	a.selectedLine = 0
	a.detailValid = false
	if len(a.lines) > 0 {
		l := a.lines[0]
		a.hasSelection = true
		a.selectedLine = l.Number
		a.selectedLineData = l
		a.table.Selected = uint64(l.Number)
	}
}

func (a *app) applyUnfilteredPage(page int, p *logdata.Page) {
	a.page = page
	a.lines = p.Lines
	a.filter = nil
	a.filterScanning = false
	a.pageLoading = false
	a.pageErr = ""
	if !p.More {
		a.totalItems = clampInt(int64(page-1)*int64(a.pageSize) + int64(len(p.Lines)))
		a.totalKnown = true
	} else if a.indexDone {
		a.totalItems = clampInt(a.indexLines)
		a.totalKnown = true
	}
	a.applySelectionAfterPage()
}

func (a *app) applyFilteredPage(page int, lines []logdata.Line, fi *logdata.FilterIndex) {
	a.page = page
	a.lines = lines
	a.filter = fi
	a.filterScanning = false
	a.pageLoading = false
	a.pageErr = ""
	a.filterErr = ""
	a.scanScanned = fi.ScannedLines
	a.scanMatches = fi.Matches
	a.scanPartial = false
	a.totalItems = clampInt(fi.Matches)
	a.totalKnown = true
	a.applySelectionAfterPage()
}

func (a *app) handleViewError(err error) {
	if errors.Is(err, logdata.ErrFileChanged) {
		a.fileChanged = true
	}
	a.pageErr = describeReadError(err)
	a.lines = nil
	a.hasSelection = false
	a.selectedLine = 0
	a.table.Selected = 0
	a.totalKnown = false
	a.indexLoading = false
}

// beginQuery cancels any prior view/search task, returns to page one and
// starts either page-one loading or a full-file filter scan.
func (a *app) beginQuery(w *host.Window, q logdata.Query) {
	if a.source == nil || a.closed {
		return
	}
	a.cancelView()
	a.viewGen++
	vg := a.viewGen
	fg := a.fileGen
	src := a.source
	pageSize := a.pageSize
	if pageSize <= 0 {
		pageSize = settings.DefaultPage
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.viewCancel = cancel
	a.appliedQuery = q
	a.page = 1
	a.filter = nil
	a.lines = nil
	a.pageErr = ""
	a.filterErr = ""
	a.scanScanned, a.scanMatches, a.scanPartial = 0, 0, false
	a.pageLoading = true
	a.filterScanning = !q.IsEmpty()
	a.hasSelection = false
	a.selectedLine = 0
	a.table.Selected = 0
	a.table.Offset = 0
	a.detailScroll.Offset = 0
	a.totalKnown = false
	a.totalItems = 0
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		if q.IsEmpty() {
			p, err := src.PageContext(ctx, 1)
			if ctx.Err() != nil {
				return
			}
			a.postFinal(func() {
				if a.closed || a.fileGen != fg || a.viewGen != vg || a.source != src {
					return
				}
				a.pageLoading = false
				if err != nil {
					a.handleViewError(err)
				} else {
					a.applyUnfilteredPage(1, p)
				}
				a.w.Invalidate()
			})
			return
		}
		var lastProgress time.Time
		fi, err := src.ScanFilter(ctx, q, pageSize, func(pr logdata.FilterProgress) {
			if pr.Done {
				return
			}
			now := time.Now()
			if !lastProgress.IsZero() && now.Sub(lastProgress) < 80*time.Millisecond {
				return
			}
			lastProgress = now
			a.postProgress(func() {
				if a.closed || a.fileGen != fg || a.viewGen != vg || a.source != src {
					return
				}
				a.scanScanned = pr.ScannedLines
				a.scanMatches = pr.Matches
				a.scanPartial = true
				a.w.Invalidate()
			})
		})
		if ctx.Err() != nil {
			return
		}
		var lines []logdata.Line
		if err == nil && fi.Matches > 0 {
			start, _ := fi.PageStart(1)
			lines, err = src.CollectMatchPage(ctx, q, start, pageSize)
			if ctx.Err() != nil {
				return
			}
		}
		a.postFinal(func() {
			if a.closed || a.fileGen != fg || a.viewGen != vg || a.source != src {
				return
			}
			a.pageLoading = false
			a.filterScanning = false
			if err != nil {
				a.scanPartial = false
				a.handleViewError(err)
				a.w.Invalidate()
				return
			}
			a.applyFilteredPage(1, lines, fi)
			a.w.Invalidate()
		})
	}()
}

// beginPage loads a new page from the current result set. It never changes
// the query or scans a different scope; stale page results are rejected by
// viewGen/source identity.
func (a *app) beginPage(w *host.Window, page int) {
	if a.source == nil || a.closed || a.pageLoading || a.filterScanning {
		return
	}
	page = max(1, min(page, a.maxPage()))
	if page == a.page && len(a.lines) > 0 && a.pageErr == "" {
		return
	}
	if a.appliedQuery.IsEmpty() {
		if !a.indexDone {
			a.feedback.Toast(w, "索引尚未完成，请稍候", false)
			return
		}
	} else if a.filter == nil {
		return
	}
	a.cancelView()
	a.viewGen++
	vg := a.viewGen
	fg := a.fileGen
	src := a.source
	q := a.appliedQuery
	fi := a.filter
	pageSize := a.pageSize
	ctx, cancel := context.WithCancel(context.Background())
	a.viewCancel = cancel
	a.page = page
	a.pageLoading = true
	a.pageErr = ""
	a.lines = nil
	a.table.Offset = 0
	a.table.Selected = 0
	a.hasSelection = false
	a.selectedLine = 0
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		if q.IsEmpty() {
			p, err := src.PageContext(ctx, page)
			if ctx.Err() != nil {
				return
			}
			a.postFinal(func() {
				if a.closed || a.fileGen != fg || a.viewGen != vg || a.source != src {
					return
				}
				a.pageLoading = false
				if err != nil {
					a.handleViewError(err)
				} else {
					a.applyUnfilteredPage(page, p)
				}
				a.w.Invalidate()
			})
			return
		}
		start, ok := fi.PageStart(page)
		var lines []logdata.Line
		var err error
		if !ok {
			err = errors.New("page missing from filter index")
		} else {
			lines, err = src.CollectMatchPage(ctx, q, start, pageSize)
			if err == nil && len(lines) == 0 {
				err = logdata.ErrFileChanged
			}
		}
		if ctx.Err() != nil {
			return
		}
		a.postFinal(func() {
			if a.closed || a.fileGen != fg || a.viewGen != vg || a.source != src {
				return
			}
			a.pageLoading = false
			if err != nil {
				a.handleViewError(err)
			} else {
				a.applyFilteredPage(page, lines, fi)
			}
			a.w.Invalidate()
		})
	}()
}

func (a *app) selectLine(key uint64) bool {
	for i := range a.lines {
		if uint64(a.lines[i].Number) == key {
			a.table.Selected = key
			a.selectedLine = a.lines[i].Number
			a.selectedLineData = a.lines[i]
			a.hasSelection = true
			a.detailValid = false
			a.detailScroll.Offset = 0
			if a.w != nil {
				a.w.Invalidate()
			}
			return true
		}
	}
	return false
}

func (a *app) selectRowIndex(i int) bool {
	if i < 0 || i >= len(a.lines) {
		return false
	}
	return a.selectLine(uint64(a.lines[i].Number))
}

func (a *app) moveSelection(delta int) bool {
	if len(a.lines) == 0 {
		return false
	}
	idx := -1
	for i := range a.lines {
		if a.lines[i].Number == a.selectedLine {
			idx = i
			break
		}
	}
	if idx < 0 {
		idx = 0
	} else {
		idx = max(0, min(len(a.lines)-1, idx+delta))
	}
	if a.table.Visible > 0 {
		if idx < a.table.Offset {
			a.table.Offset = idx
		} else if idx >= a.table.Offset+a.table.Visible {
			a.table.Offset = idx - a.table.Visible + 1
		}
	}
	return a.selectRowIndex(idx)
}

func (a *app) startExport(w *host.Window, target string, format logdata.ExportFormat, overwrite bool) {
	if a.source == nil {
		a.feedback.Toast(w, "请先打开日志文件", false)
		return
	}
	if a.exportBusy {
		a.feedback.Toast(w, "已有导出任务正在进行", false)
		return
	}
	if !a.appliedQuery.IsEmpty() && (a.filter == nil || !a.filter.Done || a.filterScanning) {
		a.feedback.Toast(w, "请等待搜索扫描完成后再导出", false)
		return
	}
	src := a.source
	fg := a.fileGen
	q := a.appliedQuery
	a.exportGen++
	eg := a.exportGen
	ctx, cancel := context.WithCancel(context.Background())
	a.exportCancel = cancel
	a.exportBusy = true
	a.exportCanceling = false
	a.exportFormat = format
	a.exportProgress = logdata.ExportProgress{}
	a.exportMsg = ""
	a.exportDanger = false
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		defer cancel()
		var lastPost time.Time
		stats, err := src.Export(ctx, logdata.ExportOptions{
			Format:    format,
			Query:     q,
			Path:      target,
			Overwrite: overwrite,
			Progress: func(pr logdata.ExportProgress) {
				if pr.Done {
					return
				}
				now := time.Now()
				if !lastPost.IsZero() && now.Sub(lastPost) < 80*time.Millisecond {
					return
				}
				lastPost = now
				a.postProgress(func() {
					if a.closed || a.fileGen != fg || a.exportGen != eg {
						return
					}
					a.exportProgress = pr
					a.w.Invalidate()
				})
			},
		})

		a.postFinal(func() {
			if a.closed || a.fileGen != fg || a.exportGen != eg {
				return
			}
			a.exportBusy = false
			a.exportCanceling = false
			a.exportCancel = nil
			a.exportProgress = logdata.ExportProgress{}
			if err != nil {
				switch {
				case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
					a.exportMsg = "导出已取消，旧目标保持不变"
					a.exportDanger = false
				case errors.Is(err, logdata.ErrSameSource):
					a.exportMsg = "导出失败：目标不能是源文件或其别名，请选择其他位置"
					a.exportDanger = true
				case errors.Is(err, logdata.ErrTargetExists):
					a.exportMsg = "导出失败：目标已存在或已被更改，请重新选择"
					a.exportDanger = true
				case errors.Is(err, logdata.ErrFileChanged):
					a.exportMsg = "导出失败：源文件已发生变化，旧目标保持不变"
					a.exportDanger = true
					a.fileChanged = true
				default:
					a.exportMsg = "导出失败，旧目标保持不变"
					a.exportDanger = true
				}
			} else {
				kind := "原文"
				if format == logdata.FormatCSV {
					kind = "CSV"
				}
				a.exportMsg = fmt.Sprintf("已导出%s %d 条记录", kind, stats.Matches)
				a.exportDanger = false
			}
			a.feedback.Toast(a.w, a.exportMsg, a.exportDanger)
			a.w.Invalidate()
		})
	}()
}

func (a *app) openSettings(w *host.Window) {
	a.settingsDraft = a.settings
	a.settingsDraft.Version = settings.Version
	a.settingsOpen = true
	a.settingsError = ""
	w.Invalidate()
}

func (a *app) applySettings(w *host.Window) {
	if err := a.settingsDraft.Validate(); err != nil {
		a.settingsError = "设置值无效，请检查每页条数和主题"
		w.Invalidate()
		return
	}
	if err := settings.Save(a.settingsPath, a.settingsDraft); err != nil {
		a.settingsError = "保存设置失败，请检查配置目录写入权限"
		w.Invalidate()
		return
	}
	oldPageSize := a.settings.PageSize
	oldCase := a.matchCase
	a.settings = a.settingsDraft
	a.settingsOpen = false
	a.settingsError = ""
	a.pageSize = a.settings.PageSize
	a.matchCase = a.settings.MatchCase
	w.SetTheme(gfx.DefaultTheme(a.settings.Dark()))
	if a.source != nil {
		if a.settings.PageSize != oldPageSize {
			_ = a.source.SetPageSize(a.settings.PageSize)
		}
		if a.settings.PageSize != oldPageSize || (a.matchCase != oldCase && !a.appliedQuery.IsEmpty()) {
			q := a.appliedQuery
			q.MatchCase = a.matchCase
			a.beginQuery(w, q)
		}
	}
	a.feedback.Toast(w, "设置已保存", false)
	w.Invalidate()
}

func (a *app) toggleTheme(w *host.Window) {
	if a.settings.Theme == "dark" {
		a.settings.Theme = "light"
	} else {
		a.settings.Theme = "dark"
	}
	a.settingsDraft = a.settings
	w.SetTheme(gfx.DefaultTheme(a.settings.Dark()))
	if err := settings.Save(a.settingsPath, a.settings); err != nil {
		a.feedback.Toast(w, "主题已切换，但设置保存失败", true)
	} else {
		a.feedback.Toast(w, "已切换主题", false)
	}
	w.Invalidate()
}

func (a *app) retry(w *host.Window) {
	if a.source == nil {
		if a.filePath != "" {
			a.openPath(w, a.filePath)
		} else {
			a.startOpenDialog(w)
		}
		return
	}
	if a.fileChanged {
		a.openPath(w, a.filePath)
		return
	}
	if a.indexErr != "" {
		a.indexErr = ""
		a.startIndex(w, a.source, a.fileGen)
		w.Invalidate()
		return
	}
	if a.pageErr != "" || a.filterErr != "" {
		a.beginQuery(w, a.appliedQuery)
		w.Invalidate()
		return
	}
	a.beginQuery(w, a.currentQuery())
	w.Invalidate()
}

func (a *app) startOpenDialog(w *host.Window) {
	path, ok, err := w.ChooseFile(host.FileDialog{
		Title: "打开日志文件（只读）",
		Filters: []host.FileFilter{
			{Name: "日志与文本", Pattern: "*.log;*.txt;*.out;*.jsonl"},
			{Name: "所有文件", Pattern: "*.*"},
		},
	})
	if err != nil {
		a.feedback.Toast(w, "无法打开文件对话框", true)
		return
	}
	if ok && path != "" {
		a.openPath(w, path)
	}
}

func (a *app) startExportDialog(w *host.Window, format logdata.ExportFormat) {
	if a.source == nil {
		a.feedback.Toast(w, "请先打开日志文件", false)
		return
	}
	if a.exportBusy {
		a.feedback.Toast(w, "已有导出任务正在进行", false)
		return
	}
	if !a.appliedQuery.IsEmpty() && (a.filter == nil || !a.filter.Done || a.filterScanning) {
		a.feedback.Toast(w, "请等待搜索扫描完成后再导出", false)
		return
	}
	ext := ".log"
	name := "筛选结果"
	filterName := "原文日志"
	if format == logdata.FormatCSV {
		ext = ".csv"
		name = "筛选结果.csv"
		filterName = "CSV 表格"
	}
	path, ok, err := w.ChooseFile(host.FileDialog{
		Title:             "导出当前筛选结果",
		Name:              name,
		DefaultExt:        ext,
		Save:              true,
		NoOverwritePrompt: false,
		Filters: []host.FileFilter{
			{Name: filterName, Pattern: "*" + ext},
			{Name: "所有文件", Pattern: "*.*"},
		},
	})
	if err != nil {
		a.feedback.Toast(w, "无法打开保存对话框", true)
		return
	}
	if ok && path != "" {
		// The dialog only asks for confirmation for a file already present.
		// Do not grant overwrite permission to a delayed worker on a new path.
		_, err := os.Stat(path)
		a.startExport(w, path, format, err == nil)
	}
}

func (a *app) levelMenuItems() []widget.MenuItem {
	items := []widget.MenuItem{
		{Command: cmdLevelAll, Label: "全部等级", Checked: a.levelFilter == logdata.FilterAll},
		{Command: cmdLevelDebug, Label: "DEBUG", Checked: a.levelFilter == logdata.FilterDebug},
		{Command: cmdLevelInfo, Label: "INFO", Checked: a.levelFilter == logdata.FilterInfo},
		{Command: cmdLevelWarn, Label: "WARN", Checked: a.levelFilter == logdata.FilterWarn},
		{Command: cmdLevelError, Label: "ERROR", Checked: a.levelFilter == logdata.FilterError},
		{Command: cmdLevelFatal, Label: "FATAL", Checked: a.levelFilter == logdata.FilterFatal},
		{Command: cmdLevelUnknown, Label: "未知", Checked: a.levelFilter == logdata.FilterUnknown},
	}
	return items
}

func (a *app) levelLabel() string {
	switch a.levelFilter {
	case logdata.FilterAll:
		return "全部等级"
	default:
		return a.levelFilter.String()
	}
}

func (a *app) setLevel(w *host.Window, f logdata.LevelFilter) {
	if a.levelFilter == f {
		return
	}
	a.levelFilter = f
	if a.source != nil {
		a.beginQuery(w, a.currentQuery())
	} else {
		w.Invalidate()
	}
}

func (a *app) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if a.closed {
		return
	}
	if a.settingsOpen {
		a.activateSettings(w, id, cmd)
		return
	}
	// Sync pager fields before Handle in case Activate runs before a Draw.
	a.syncPager()
	if a.pager.Handle(cmd, cmdPrevPage, cmdNextPage) {
		a.beginPage(w, a.pager.Page)
		return
	}
	switch cmd {
	case cmdMore:
		_ = a.toolbar.OpenMore(w)
	case cmdOpen:
		a.startOpenDialog(w)
	case cmdSearch:
		if a.source == nil {
			a.feedback.Toast(w, "请先打开日志文件", false)
			return
		}
		a.beginQuery(w, a.currentQuery())
	case cmdClearFilter:
		a.searchEdit.Value = ""
		a.matchCase = a.settings.MatchCase
		a.levelFilter = logdata.FilterAll
		if a.source != nil {
			a.beginQuery(w, logdata.Query{})
		}
	case cmdToggleCase:
		a.matchCase = !a.matchCase
		if a.source != nil {
			a.beginQuery(w, a.currentQuery())
		}
	case cmdLevel:
		if !widget.OpenMenu(w, id, a.levelMenuItems()) {
			a.feedback.Toast(w, "无法打开等级菜单", true)
		}
	case cmdLevelAll:
		a.setLevel(w, logdata.FilterAll)
	case cmdLevelDebug:
		a.setLevel(w, logdata.FilterDebug)
	case cmdLevelInfo:
		a.setLevel(w, logdata.FilterInfo)
	case cmdLevelWarn:
		a.setLevel(w, logdata.FilterWarn)
	case cmdLevelError:
		a.setLevel(w, logdata.FilterError)
	case cmdLevelFatal:
		a.setLevel(w, logdata.FilterFatal)
	case cmdLevelUnknown:
		a.setLevel(w, logdata.FilterUnknown)
	case cmdExportRaw:
		a.startExportDialog(w, logdata.FormatRaw)
	case cmdExportCSV:
		a.startExportDialog(w, logdata.FormatCSV)
	case cmdCancelExport:
		if a.exportBusy && !a.exportCanceling {
			a.exportCanceling = true
			a.cancelExport()
			a.feedback.Toast(w, "正在取消导出…", false)
			w.Invalidate()
		}
	case cmdRetry:
		a.retry(w)
	case cmdTheme:
		a.toggleTheme(w)
	case cmdSettings:
		a.openSettings(w)
	case cmdTable:
		if key := a.table.Row(id); key != 0 {
			a.selectLine(key)
		}
	case cmdDismissNotice:
		a.startupNotice = ""
	default:
		return
	}
	w.Invalidate()
}

func (a *app) activateSettings(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case cmdMore:
		// Settings is a focused panel; ignore toolbar overflow beneath it.
	case cmdSettingsClose:
		a.settingsOpen = false
		a.settingsError = ""
		a.settingsDraft = a.settings
	case cmdSettingsApply:
		a.applySettings(w)
	case cmdSettingsDefaults:
		a.settingsDraft = settings.Defaults()
		a.settingsError = ""
	case cmdSettingsLight:
		a.settingsDraft.Theme = "light"
	case cmdSettingsDark:
		a.settingsDraft.Theme = "dark"
	case cmdSettingsCase:
		a.settingsDraft.MatchCase = !a.settingsDraft.MatchCase
	case cmdSettingsPage50:
		a.settingsDraft.PageSize = 50
	case cmdSettingsPage100:
		a.settingsDraft.PageSize = 100
	case cmdSettingsPage200:
		a.settingsDraft.PageSize = 200
	case cmdSettingsPage500:
		a.settingsDraft.PageSize = 500
	default:
		return
	}
	w.Invalidate()
}

func (a *app) Key(w *host.Window, ev host.KeyEvent) bool {
	if a.closed || ev.Alt {
		return false
	}
	if ev.Key == 0x1B { // Escape
		if a.settingsOpen {
			a.Activate(w, 0, cmdSettingsClose)
			return true
		}
		if a.exportBusy && !a.exportCanceling {
			a.Activate(w, 0, cmdCancelExport)
			return true
		}
		return false
	}
	if a.settingsOpen {
		return false
	}
	if ev.Ctrl && !ev.Shift {
		switch ev.Key {
		case 'O', 'o':
			a.Activate(w, 0, cmdOpen)
			return true
		case 'F', 'f':
			a.searchEdit.RequestFocus()
			w.Invalidate()
			return true
		}
	}
	switch ev.Key {
	case 0x21: // PageUp
		a.Activate(w, 0, cmdPrevPage)
		return true
	case 0x22: // PageDown
		a.Activate(w, 0, cmdNextPage)
		return true
	case 0x26: // Up
		return a.moveSelection(-1)
	case 0x28: // Down
		return a.moveSelection(1)
	case 0x74: // F5
		a.retry(w)
		return true
	}
	return false
}

func pointInRect(r gfx.Rect, p gfx.Point) bool {
	return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom
}

func (a *app) Wheel(pt gfx.Point, delta int) {
	if a.closed || a.settingsOpen || delta == 0 || a.w == nil {
		return
	}
	if pointInRect(a.lastDetailRect, pt) {
		if a.detailScroll.Wheel(pt, delta, max(int32(24), a.wheelStep)) {
			a.w.Invalidate()
		}
		return
	}
	if !pointInRect(a.lastTableRect, pt) && !pointInRect(a.lastPagerRect, pt) {
		return
	}
	a.wheel += delta
	steps := a.wheel / 120
	a.wheel %= 120
	if steps == 0 {
		return
	}
	if len(a.lines) > a.table.Visible && a.table.Visible > 0 {
		maxOff := max(0, len(a.lines)-a.table.Visible)
		next := max(0, min(maxOff, a.table.Offset+steps*3))
		if next != a.table.Offset {
			a.table.Offset = next
			a.w.Invalidate()
			return
		}
	}
	if steps > 0 {
		if a.page < a.maxPage() {
			a.beginPage(a.w, a.page+steps)
		}
	} else if a.page > 1 {
		a.beginPage(a.w, a.page+steps)
	}
}

func (a *app) Drag(id host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
	if cmd != cmdDetailScroll {
		return false
	}
	if a.detailScroll.Drag(pt.Y, start) {
		if a.w != nil {
			a.w.Invalidate()
		}
	}
	return true
}

func (a *app) syncPager() {
	a.pager.Page = a.page
	a.pager.PageSize = a.pageSize
	a.pager.Total = a.totalItems
	if !a.totalKnown {
		if a.appliedQuery.IsEmpty() {
			a.pager.Total = clampInt(a.indexLines)
		} else {
			a.pager.Total = clampInt(a.scanMatches)
		}
	}
	a.pager.Loading = a.pageLoading || a.filterScanning || (a.source != nil && a.appliedQuery.IsEmpty() && !a.indexDone && !a.totalKnown) || (a.source != nil && !a.appliedQuery.IsEmpty() && a.filter == nil)
}
