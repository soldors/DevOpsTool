// Command textviewer demonstrates P21 large read-only text and incremental logs
// using public WinUI APIs only: locally generated batches, pause/resume, Follow,
// search navigation, eviction counters and bounded selection / chunked io.Writer
// output in memory. Only opens files chosen by the user and never touches the clipboard.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	demoMaxLines     = 4000
	demoMaxBytes     = 4 << 20 // 4 MiB payload budget
	demoBatchLines   = 24
	demoTickInterval = 40 * time.Millisecond

	cmdPauseResume  host.CommandID = 11
	cmdFollowBottom host.CommandID = 12
	cmdNextQuery    host.CommandID = 13
	cmdToggleCase   host.CommandID = 14
	cmdPrevMatch    host.CommandID = 15
	cmdNextMatch    host.CommandID = 16
	cmdSelectPage   host.CommandID = 17
	cmdStreamOut    host.CommandID = 18
	cmdSimWriteFail host.CommandID = 19
	cmdOpenFile     host.CommandID = 20

	idPauseResume  host.WidgetID = 0x3101
	idFollowBottom host.WidgetID = 0x3102
	idNextQuery    host.WidgetID = 0x3103
	idToggleCase   host.WidgetID = 0x3104
	idPrevMatch    host.WidgetID = 0x3105
	idNextMatch    host.WidgetID = 0x3106
	idSelectPage   host.WidgetID = 0x3107
	idStreamOut    host.WidgetID = 0x3108
	idSimFail      host.WidgetID = 0x3109
	idOpenFile     host.WidgetID = 0x310A
)

var demoQueries = []string{"ERROR", "WARN", "中文关键字", "INFO"}

// memShortWriter is an in-memory io.Writer demonstrating chunked export and
// optional simulated short writes / faults — never writes to files.
type memShortWriter struct {
	buf       bytes.Buffer
	shortBy   int // when >0, accepts at most shortBy bytes per call
	failAfter int // fail on call index >= failAfter (-1 = never)
	calls     int
}

func (w *memShortWriter) Write(p []byte) (int, error) {
	if w.failAfter >= 0 && w.calls >= w.failAfter {
		w.calls++
		return 0, errors.New("示例模拟写出错误（磁盘满演示）")
	}
	w.calls++
	limit := len(p)
	if w.shortBy > 0 && w.shortBy < limit {
		limit = w.shortBy
	}
	n, _ := w.buf.Write(p[:limit])
	if n < len(p) {
		return n, nil // deliberate short write with nil error
	}
	return n, nil
}

type textDemoView struct {
	tv  widget.TextView
	src *widget.BoundedLogSource
	w   *host.Window

	paused  bool
	tickGen uint64 // timer generation guard (UI thread only)
	seq     int    // generated batch sequence (UI thread only)

	queryIdx  int
	matchCase bool
	status    string
	file      *fileTextSource
	fileName  string
	choose    func(host.FileDialog) (string, bool, error)
}

func newTextDemoView() *textDemoView {
	src := widget.NewBoundedLogSource(widget.BoundedLogConfig{
		MaxLines:     demoMaxLines,
		MaxBytes:     demoMaxBytes,
		MaxLineBytes: 64 * 1024,
	})
	d := &textDemoView{
		src:    src,
		status: "本地生成数据已就绪（未读取真实日志/文件，不写剪贴板）",
	}
	d.tv.SetShowLineNo(true)
	d.tv.Follow = true
	d.generateBatch(0)
	return d
}

func (d *textDemoView) generateBatch(seq int) {
	levels := []string{"INFO", "WARN", "ERROR", "DEBUG"}
	var sb []byte
	for i := 0; i < demoBatchLines; i++ {
		n := seq*demoBatchLines + i
		lv := levels[n%len(levels)]
		line := fmt.Sprintf("%s 中文关键字-%d 详情 payload #%d", lv, n%17, n)
		if n%5 == 0 {
			line = "ERROR " + line + " 异常示例（非真实业务数据）"
		}
		sb = append(sb, line...)
		sb = append(sb, '\r', '\n')
	}
	d.src.AppendChunk(sb)
	if seq%5 == 4 {
		d.src.AppendChunk([]byte("TAIL 分块尾段..."))
		d.src.Flush()
	}
}

func (d *textDemoView) scheduleTicks() {
	if d.w == nil {
		return
	}
	d.tickGen++
	gen := d.tickGen
	wPtr := d.w
	interval := demoTickInterval
	var scheduleNext func()
	var onUIThreadTick func()
	scheduleNext = func() {
		time.AfterFunc(interval, func() {
			// Timer goroutine only posts to window; never reads view fields.
			_ = wPtr.Post(onUIThreadTick)
		})
	}
	onUIThreadTick = func() {
		// Runs on UI thread via Window.Post:
		if d.w == nil {
			return
		}
		select {
		case <-wPtr.Done():
			return
		default:
		}
		if d.paused || d.file != nil || gen != d.tickGen {
			return
		}
		d.seq++
		d.generateBatch(d.seq)
		d.tv.NotifySourceUpdated(wPtr, d.src)
		wPtr.Invalidate()
		scheduleNext()
	}
	scheduleNext()
}

func (d *textDemoView) setPaused(p bool) {
	d.paused = p
	if p {
		d.tickGen++ // invalidate pending timer callbacks immediately on UI thread
	} else {
		d.scheduleTicks()
	}
}

func colRect(b gfx.Rect, col int, y, colW, btnH, gap int32) gfx.Rect {
	l := b.Left + int32(col)*(colW+gap)
	return gfx.Rect{Left: l, Top: y, Right: l + colW, Bottom: y + btnH}
}

func pauseLabel(p bool) string {
	if p {
		return "继续追加"
	}
	return "暂停追加"
}
func caseLabel(c bool) string {
	if c {
		return "区分大小写"
	}
	return "忽略大小写"
}

func (d *textDemoView) Draw(f *host.Frame) {
	c, px := f.Theme, f.Px
	f.Fill(f.Bounds, c.PageCanvas)
	gap := px(4)
	colW := max(px(60), (f.Bounds.Right-f.Bounds.Left-px(24)-4*gap)/5)
	btnH := px(28)
	y1 := f.Bounds.Top + px(8)
	y2 := y1 + btnH + px(6)
	rowBox := gfx.Rect{Left: f.Bounds.Left + px(8), Right: f.Bounds.Right - px(8)}

	mk := func(col int, y int32, id host.WidgetID, cmd host.CommandID, label string, primary bool) {
		style := widget.Style(0)
		if primary {
			style = widget.Primary
		}
		widget.Button(f, id, cmd, colRect(rowBox, col, y, colW, btnH, gap), label, style)
	}
	mk(0, y1, idPauseResume, cmdPauseResume, pauseLabel(d.paused), true)
	mk(1, y1, idFollowBottom, cmdFollowBottom, "跟底/跳底", false)
	mk(2, y1, idNextQuery, cmdNextQuery, "切换搜索词", false)
	mk(3, y1, idToggleCase, cmdToggleCase, caseLabel(d.matchCase), false)
	mk(4, y1, idPrevMatch, cmdPrevMatch, "上一处", false)
	mk(0, y2, idNextMatch, cmdNextMatch, "下一处(F3)", true)
	mk(1, y2, idSelectPage, cmdSelectPage, "选择当前页", false)
	mk(2, y2, idStreamOut, cmdStreamOut, "分块写出选区", false)
	mk(3, y2, idSimFail, cmdSimWriteFail, "模拟写失败", false)
	fileLabel := "打开本地文本…"
	if d.file != nil {
		fileLabel = "关闭本地文件"
	}
	mk(4, y2, idOpenFile, cmdOpenFile, fileLabel, false)

	statsBox := gfx.Rect{Left: rowBox.Left, Top: y2 + btnH + px(4), Right: rowBox.Right, Bottom: y2 + btnH + px(44)}
	f.Fill(statsBox, c.CardSurface)
	var active widget.LogSource = d.src
	var summary string
	if d.file != nil {
		active = d.file
		fst := d.file.stats()
		state := "建立稀疏索引"
		if fst.Ready {
			state = "按页缓存就绪"
		} else if e := d.file.Err(); e != nil {
			state = "读取失败"
		} else if fst.IndexDone {
			state = "已索引"
		}
		summary = fmt.Sprintf("本地文件(只读): %s 状态:%s 行:%d 缓存页:%d 在途:%d",
			d.fileName, state, fst.Lines, fst.CachedPages, fst.Pending)
	} else {
		st := d.src.Stats()
		summary = fmt.Sprintf("保留:%d/%d行 字节:%d/%d 淘汰:%d 丢弃:%dB 暂停:%v 跟底:%v 命中:%d 在途:%d",
			st.Lines, st.MaxLines, st.Bytes, st.MaxBytes, st.EvictedLines, st.DroppedBytes, d.paused, d.tv.Follow,
			d.tv.SearchStats().CachedMatches, d.tv.SearchStats().ActiveWorkers)
	}
	f.Text(statsBox, gfx.FontBody, c.Muted, summary, gfx.AlignLeft)
	f.Text(gfx.Rect{Left: rowBox.Left, Top: statsBox.Bottom, Right: rowBox.Right, Bottom: statsBox.Bottom + px(20)}, gfx.FontBody, c.Text, d.status, gfx.AlignLeft)

	bodyTop := statsBox.Bottom + px(24)
	if bodyTop >= f.Bounds.Bottom-px(4) {
		bodyTop = f.Bounds.Top + px(80)
	}
	if d.file != nil {
		d.file.setDrawing(true)
		defer d.file.setDrawing(false)
	}
	d.tv.Draw(f, f.ID(99), cmdSelectPage, gfx.Rect{Left: rowBox.Left, Top: bodyTop, Right: rowBox.Right, Bottom: f.Bounds.Bottom - px(6)}, active)
}

func (d *textDemoView) Activate(w *host.Window, id host.WidgetID, c host.CommandID) {
	switch c {
	case cmdSelectPage:
		if id != idSelectPage {
			// Row click from TextView hit target:
			d.tv.Click(id, w.Activation().Shift)
			if d.file != nil {
				d.status = "已选择文件行（只读）"
				break
			}
			if txt, _ := d.tv.SelectedTextBounded(d.src, widget.DefaultShortCopyMaxBytes); txt != "" {
				d.status = fmt.Sprintf("已选择行，选区字节数=%d", len(txt))
			}
			break
		}
		d.tv.SetSelection(d.tv.Offset, d.tv.Offset+max(1, d.tv.VisibleRows())-1)
		if d.file != nil {
			d.status = "已选择当前页（只读）"
			break
		}
		txt, tr := d.tv.SelectedTextBounded(d.src, widget.DefaultShortCopyMaxBytes)
		d.status = fmt.Sprintf("当前页选区：字节=%d 触发短复制上限=%v (上限=%d)", len(txt), tr, widget.DefaultShortCopyMaxBytes)
	case cmdPauseResume:
		if d.file != nil {
			d.status = "查看文件期间暂停生成日志"
			break
		}
		d.setPaused(!d.paused)
		d.status = fmt.Sprintf("连续批量追加已切换 paused=%v", d.paused)
	case cmdFollowBottom:
		d.tv.ScrollToBottom()
		d.status = "已重新开启跟底并跳到最新底部"
	case cmdNextQuery:
		if d.file != nil {
			d.status = "按需文件视图当前仅提供分页查看、选择与滚动"
			break
		}
		d.queryIdx = (d.queryIdx + 1) % len(demoQueries)
		q := demoQueries[d.queryIdx]
		d.tv.SetSearch(w, d.src, q, d.matchCase, widget.SearchOptions{MaxMatches: 512, BatchLines: 128})
		d.status = "已启动搜索：" + q
	case cmdToggleCase:
		if d.file != nil {
			d.status = "按需文件视图当前仅提供分页查看、选择与滚动"
			break
		}
		d.matchCase = !d.matchCase
		q := demoQueries[d.queryIdx]
		d.tv.SetSearch(w, d.src, q, d.matchCase, widget.SearchOptions{MaxMatches: 512, BatchLines: 128})
		d.status = fmt.Sprintf("大小写选项 matchCase=%v 重新搜索 %q", d.matchCase, q)
	case cmdPrevMatch:
		if d.file != nil {
			d.status = "按需文件视图当前仅提供分页查看、选择与滚动"
			break
		}
		if d.tv.PrevMatch(w, d.src) {
			d.status = "上一处命中已定位"
		}
	case cmdNextMatch:
		if d.file != nil {
			d.status = "按需文件视图当前仅提供分页查看、选择与滚动"
			break
		}
		if d.tv.NextMatch(w, d.src) {
			d.status = "下一处命中已定位"
		}
	case cmdStreamOut, cmdSimWriteFail:
		if _, err := d.exportSelection(c == cmdSimWriteFail); err != nil {
			d.status = "分块写出返回错误（已停止）：" + err.Error()
		}
	case cmdOpenFile:
		if d.file != nil {
			d.closeLocalText(w)
			d.status = "已关闭本地文件，返回本地生成日志"
		} else {
			choose := d.choose
			if choose == nil && w != nil {
				choose = w.ChooseFile
			}
			if choose == nil {
				d.status = "当前窗口不支持文件选择"
				break
			}
			path, ok, err := choose(host.FileDialog{
				Title: "打开本地 UTF-8 文本（只读）",
				Filters: []host.FileFilter{
					{Name: "文本文件", Pattern: "*.txt;*.log;*.json;*.xml;*.sql;*.md;*.csv"},
					{Name: "所有文件", Pattern: "*.*"},
				},
			})
			if err != nil {
				d.status = "无法选择文件：" + err.Error()
			} else if !ok || path == "" {
				d.status = "已取消打开文件"
			} else if err := d.openLocalText(w, path); err != nil {
				d.status = "打开文件失败：" + err.Error()
			}
		}
	}
	if w != nil {
		w.Invalidate()
	}
}

// exportSelection streams current selection to an in-memory short-write writer
// (or simulated failure writer), never touching files or clipboard.
func (d *textDemoView) exportSelection(simulateFail bool) (int64, error) {
	if d.file != nil {
		err := errors.New("按需文件视图当前未启用导出")
		d.status = err.Error()
		return 0, err
	}
	if d.tv.Offset < 0 {
		return 0, errors.New("无有效行")
	}
	if d.w == nil {
		return 0, errors.New("窗口未就绪")
	}
	wr := &memShortWriter{shortBy: 23, failAfter: -1} // force short writes
	if simulateFail {
		wr.failAfter = 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := d.tv.WriteSelectedTo(ctx, wr, d.src, widget.SelectionWriteOptions{ChunkBytes: 1024})
	d.status = fmt.Sprintf("分块写出到内存：接受字节=%d 模拟故障=%v err=%v", n, simulateFail, err)
	if d.w != nil {
		d.w.Invalidate()
	}
	return n, err
}

// Key supports F3 next match and Shift+F3 previous match via host.KeyView.
func (d *textDemoView) Key(w *host.Window, ev host.KeyEvent) bool {
	switch ev.Key {
	case 114: // VK_F3
		if d.file != nil {
			d.status = "按需文件视图当前仅提供分页查看、选择与滚动"
			if w != nil {
				w.Invalidate()
			}
			return true
		}
		if ev.Shift {
			return d.tv.PrevMatch(w, d.src)
		}
		return d.tv.NextMatch(w, d.src)
	case 40, 38, 33, 34, 36, 35, 37, 39:
		return d.tv.Key(w, ev)
	}
	return false
}

func (d *textDemoView) Wheel(pt gfx.Point, delta int) { d.tv.Wheel(pt, delta) }

// Drag routes vertical and horizontal scrollbar drags (host.DragView).
func (d *textDemoView) Drag(id host.WidgetID, _ host.CommandID, pt gfx.Point, start bool) bool {
	if d.tv.IsScrollBar(id) {
		return d.tv.Drag(pt.Y, start)
	}
	if d.tv.IsHScrollBar(id) {
		return d.tv.HDrag(pt.X, start)
	}
	return false
}

// Copy writes bounded selection to in-memory buffer (never system clipboard).
func (d *textDemoView) Copy(*host.Window, host.WidgetID, host.CommandID) {
	_, _ = d.exportSelection(false)
}

// CanClose stops tick timers before destruction (host.CloseView).
func (d *textDemoView) CanClose(*host.Window) bool {
	d.setPaused(true)
	return true
}

func openDemoWindow(a *host.App, withTimers bool) (*host.Window, *textDemoView, error) {
	d := newTextDemoView()
	w, err := a.Open(host.Options{Title: "P21 大文本与增量日志示例", Width: 980, Height: 680, MinWidth: 640, MinHeight: 420}, d)
	if err != nil {
		return nil, nil, err
	}
	d.w = w
	d.choose = w.ChooseFile
	if withTimers {
		d.scheduleTicks()
	}
	return w, d, nil
}

func (d *textDemoView) closeLocalText(w *host.Window) {
	if d.file == nil {
		return
	}
	d.file.Close()
	d.file = nil
	d.fileName = ""
	d.tv.ClearSearch()
	d.tv.SetWrap(false)
	d.tv.SetSource(w, d.src)
	if !d.paused {
		d.scheduleTicks()
	}
	if w != nil {
		w.Invalidate()
	}
}

func (d *textDemoView) openLocalText(w *host.Window, path string) error {
	if w == nil {
		return errors.New("窗口尚未就绪")
	}
	if old := d.file; old != nil {
		old.Close()
		d.file = nil
	}
	d.fileName = filepath.Base(path)
	d.tickGen++ // pause generated log notifications while a file owns the view
	src := newFileSource(path, nil)
	d.file = src
	d.tv.ClearSearch()
	d.tv.SetSource(w, src)
	d.tv.SetWrap(true)
	d.tv.Follow = false
	d.status = "正在后台建立稀疏索引与分页缓存（UI 不等待磁盘）"
	attached := false
	refresh := func() {
		if d.file != src {
			return
		}
		if e := src.Err(); e != nil {
			d.closeLocalText(w)
			d.status = "本地文件读取失败：" + e.Error()
			return
		}
		if !attached && src.Ready() {
			attached = true
			d.tv.SetSource(w, src)
			d.status = fmt.Sprintf("本地文件按需读取：%s（只读，分页缓存）", d.fileName)
		}
		w.Invalidate()
	}
	src.onChange = func() {
		for !w.Post(refresh) {
			select {
			case <-w.Done():
				return
			case <-src.ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	src.wg.Add(1)
	go func() {
		if err := src.open(); err != nil {
			src.setErr(err)
			src.wg.Done()
			return
		}
		src.run()
	}()
	// Programmatic Window.Close bypasses CanClose. Tie the file to Done too.
	go func() {
		select {
		case <-w.Done():
			src.Close()
		case <-src.ctx.Done():
		}
	}()
	w.Invalidate()
	return nil
}

func runApp() error {
	return host.Run(func(a *host.App) error {
		_, _, err := openDemoWindow(a, true)
		return err
	})
}

func runSmokeCheck() error {
	return host.Run(func(a *host.App) error {
		w, d, err := openDemoWindow(a, false) // timers off in smoke -> deterministic synchronous check
		if err != nil {
			return err
		}
		defer w.Close()
		d.generateBatch(10)
		d.tv.SetSearch(nil, d.src, "ERROR", true, widget.SearchOptions{MaxMatches: 64, BatchLines: 128})
		for d.tv.StepSearchBatch(d.src) {
		}
		if d.tv.SearchStats().CachedMatches == 0 {
			return errors.New("smoke: expected matches for ERROR query")
		}
		d.tv.SetSelection(0, 4)
		txt, tr := d.tv.SelectedTextBounded(d.src, widget.DefaultShortCopyMaxBytes)
		if txt == "" || tr {
			return errors.New("smoke: selection copy failed")
		}
		n, err := d.exportSelection(false)
		if err != nil || n <= 0 {
			return fmt.Errorf("smoke: export failed n=%d err=%v", n, err)
		}
		return nil
	})
}

func main() {
	smoke := flag.Bool("smoke", false, "在私有桌面运行自检后退出")
	flag.Parse()
	if *smoke {
		os.Exit(host.RunChecks(30*time.Second, func() int {
			if err := runSmokeCheck(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}))
	}
	if err := runApp(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
