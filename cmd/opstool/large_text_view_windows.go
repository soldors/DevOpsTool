package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	viewFind host.CommandID = iota + 1
	viewPrev
	viewNext
	viewCase
	viewSelect
	viewCopy
	viewCopyAll
	viewSaveSelection
	viewSaveAll
	viewClose
	viewCancel
	viewGoto
	viewCharMode
	viewWrap
)

type textExport struct {
	cancel  context.CancelFunc
	claimed atomic.Bool
	done    chan struct{}
}

func (e *textExport) stop() {
	if e != nil && e.claimed.CompareAndSwap(false, true) {
		e.cancel()
	}
}

type largeTextView struct {
	src         *largeTextSource
	tv          widget.TextView
	edit        host.Edit
	matchCase   bool
	note, scope string
	ctx         context.Context
	cancel      context.CancelFunc
	export      *textExport
	copyPending bool
	gotoMode    bool
	ready       chan struct{}
	choose      func(host.FileDialog) (string, bool, error)
	copy        func(string, func(error)) error
}

func (v *largeTextView) close() {
	v.cancel()
	v.export.stop()
	v.tv.ClearSearch()
	v.copy = nil
	v.choose = nil
}

// Window.Post can reject tasks when the queue is full. Do not lose the
// completion or keep retrying after the owning window has closed.
func postText(ctx context.Context, w *host.Window, fn func()) {
	for ctx.Err() == nil {
		if w.Post(func() {
			if ctx.Err() == nil {
				fn()
				w.Invalidate()
			}
		}) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-w.Done():
			return
		case <-time.After(16 * time.Millisecond):
		}
	}
}

func (d *nativeWindow) openLargeText(title, scope string, records []string) bool {
	if len(records) == 0 {
		d.setToast("暂无可查看的文本")
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	v := &largeTextView{ctx: ctx, cancel: cancel, scope: scope, edit: host.Edit{Placeholder: "查找文本（Ctrl+F）", Submit: viewFind}, ready: make(chan struct{})}
	v.tv.ShowLineNo = true
	v.tv.SetCharacterSelectionEnabled(true)
	v.tv.SetSelection(-1, -1)
	v.edit.RequestFocus()
	size := 0
	for _, s := range records {
		size += min(len(s), 256<<10)
		if size >= 256<<10 {
			break
		}
	}
	// Large indexes are cancellable. Only the UI thread installs results.
	if size < 256<<10 && len(records) < 2048 {
		var err error
		v.src, err = indexLargeText(ctx, records)
		if err != nil {
			cancel()
			d.setToast(err.Error())
			return false
		}
		close(v.ready)
	}
	if !d.openWinUIModal(modalLargeText, title, 880, 580, v, v.close) {
		cancel()
		return false
	}
	w := d.modal.winuiWin
	d.modal.largeText = v
	v.choose = w.ChooseFile
	// The desktop tests use the application's private clipboard. On real
	// desktops use the owning WinUI window's asynchronous retry and errors.
	v.copy = w.CopyText
	if clipboardWriter != nil || isolatedClipboard != nil {
		v.copy = func(text string, done func(error)) error {
			if !d.copyForInput(text, func() { done(nil) }) {
				return errors.New("复制失败")
			}
			return nil
		}
	}
	if v.src == nil {
		go func() {
			defer close(v.ready)
			src, err := indexLargeText(ctx, records)
			postText(ctx, w, func() {
				if err != nil {
					v.note = err.Error()
					return
				}
				v.src = src
				v.tv.SetSource(w, src)
				if v.edit.Value != "" {
					v.search(w, false)
				}
			})
		}()
	}
	return true
}

func (v *largeTextView) Draw(f *host.Frame) {
	b, px := f.Bounds, f.Px
	left, right := b.Left+px(16), b.Right-px(16)
	y, h, gap := b.Top+px(12), px(30), px(6)
	width := max(1, right-left)
	step := min(px(82), width/5)
	editWidth := width - 4*step
	if _, err := widget.TextField(f, f.ID(100), &v.edit, dialogBox(left, y, editWidth, h)); err != nil {
		v.note = "无法创建查找框"
	}
	button := func(cmd host.CommandID, x, y, width int32, label string, style widget.Style) {
		if width > gap {
			dialogButton(f, cmd, dialogBox(x+gap, y, width-gap, h), label, style)
		}
	}
	x := left + editWidth
	button(viewFind, x, y, step, "查找", widget.Primary)
	button(viewPrev, x+step, y, step, "上一处", 0)
	button(viewNext, x+2*step, y, step, "下一处", 0)
	var caseStyle widget.Style
	if v.matchCase {
		caseStyle = widget.Selected
	}
	button(viewCase, x+3*step, y, step, "区分大小写", caseStyle)
	y += h + px(8)
	footer := b.Bottom - px(78)
	body := gfx.Rect{Left: left, Top: y, Right: right, Bottom: footer - px(34)}
	if v.src != nil {
		v.tv.Draw(f, f.ID(101), viewSelect, body, v.src)
	}
	status := v.statusText()
	f.Text(dialogBox(left, body.Bottom, width, px(32)), gfx.FontSub, f.Theme.Text, status, gfx.AlignLeft)
	step = min(px(112), width/5)
	var disabled widget.Style
	if v.src == nil {
		disabled = widget.Disabled
	}
	button(viewCopy, left-gap, footer, step, "复制选区", disabled)
	button(viewCopyAll, left+step-gap, footer, step, "复制全部", disabled)
	if v.export != nil {
		button(viewCancel, left+2*step-gap, footer, step, "取消导出", 0)
	} else {
		button(viewSaveSelection, left+2*step-gap, footer, step, "导出选区…", disabled)
		button(viewSaveAll, left+3*step-gap, footer, step, "导出全部…", disabled)
	}
	button(viewClose, right-step, footer, step, "关闭", 0)
	row2 := footer + h + px(6)
	bw := width / 4
	charLabel := "字符选择:开"
	if !v.tv.CharacterSelectionEnabled() {
		charLabel = "字符选择:关"
	}
	wrapLabel := "自动折行:关"
	if v.tv.WrapEnabled() {
		wrapLabel = "自动折行:开"
	}
	var charStyle, wrapStyle widget.Style
	if v.tv.CharacterSelectionEnabled() {
		charStyle = widget.Selected
	}
	if v.tv.WrapEnabled() {
		wrapStyle = widget.Selected
	}
	button(viewCharMode, left-gap, row2, bw, charLabel, charStyle)
	button(viewWrap, left+bw-gap, row2, bw, wrapLabel, wrapStyle)
	button(viewGoto, left+2*bw-gap, row2, width-2*bw, "跳转行 (Ctrl+G)", 0)
}

func (v *largeTextView) statusText() string {
	status := v.scope
	if v.src != nil {
		status += fmt.Sprintf(" · %d 行", v.src.Len())
		stats := v.tv.SearchStats()
		if stats.Query != "" {
			switch {
			case stats.Partial && stats.Searching:
				status += fmt.Sprintf(" · 继续查找中，已缓存 %d 处，已扫描 %d 行", stats.CachedMatches, stats.ScannedLines)
			case stats.Partial:
				status += fmt.Sprintf(" · 仅缓存 %d 处，已扫描 %d 行（缓存不完整，可继续翻页）", stats.CachedMatches, stats.ScannedLines)
			case stats.Searching:
				status += fmt.Sprintf(" · 查找中，已找到 %d 处，已扫描 %d 行", stats.CachedMatches, stats.ScannedLines)
			default:
				status += fmt.Sprintf(" · %d 处匹配，已扫描 %d 行", stats.CachedMatches, stats.ScannedLines)
			}
			if line, col, ok := v.tv.CurrentMatchPosition(v.src); ok {
				status += fmt.Sprintf(" · 当前第 %d 行第 %d 列", line, col)
			}
		}
	} else if v.note == "" {
		status += " · 正在建立行索引…"
	}
	if v.note != "" {
		status += " · " + v.note
	}
	return status
}

func (v *largeTextView) search(w *host.Window, prev bool) {
	if v.src == nil {
		return
	}
	if v.gotoMode {
		v.exitGoto()
	}
	v.note = ""
	if v.tv.SearchQuery() != v.edit.Value || v.tv.SearchStats().MatchCase != v.matchCase {
		v.tv.SetSearch(w, v.src, v.edit.Value, v.matchCase, widget.SearchOptions{MaxMatches: 1024, BatchLines: 128})
		// The search controller selects the first hit when its batch arrives.
		if v.edit.Value != "" {
			v.tv.NextMatch(w, v.src)
		}
	} else if prev {
		v.tv.PrevMatch(w, v.src)
	} else {
		v.tv.NextMatch(w, v.src)
	}
}

func (v *largeTextView) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case viewClose:
		w.Close()
		return
	case viewSelect:
		if v.tv.CharacterSelectionEnabled() {
			if v.tv.PointerDown(id, w.Activation().Point, w.Activation().Shift) {
				v.note = ""
			}
		} else if v.tv.Click(id, w.Activation().Shift) {
			v.note = ""
		}
	case viewCharMode:
		enabled := !v.tv.CharacterSelectionEnabled()
		v.tv.SetSelection(-1, -1)
		v.tv.SetCharacterSelectionEnabled(enabled)
		if enabled {
			v.note = "字符选择：拖动选择 UTF-8 字符，Ctrl+C 复制"
		} else {
			v.note = "行选择：点击行并配合 Shift"
		}
	case viewWrap:
		v.tv.SetWrap(!v.tv.WrapEnabled())
		if v.tv.WrapEnabled() {
			v.note = "自动折行：开（不修改原文）"
		} else {
			v.note = "自动折行：关（横向滚动）"
		}
	case viewCase:
		v.matchCase = !v.matchCase
		v.search(w, false)
	case viewFind, viewNext, viewPrev:
		if cmd == viewFind && v.gotoMode {
			v.submitGoto(w)
		} else {
			v.search(w, cmd == viewPrev)
		}
	case viewGoto:
		v.beginGoto(w)
	case viewCopy, viewCopyAll:
		v.copyRange(w, cmd == viewCopyAll)
	case viewSaveSelection, viewSaveAll:
		v.save(w, cmd == viewSaveAll)
	case viewCancel:
		v.export.stop()
	}
	w.Invalidate()
}

func (v *largeTextView) Key(w *host.Window, e host.KeyEvent) bool {
	if e.Ctrl && e.Key == 'G' {
		v.beginGoto(w)
		return true
	}
	if e.Ctrl && e.Key == 'F' {
		v.exitGoto()
		v.edit.RequestFocus()
		return true
	}
	if e.Key == 114 {
		v.search(w, e.Shift)
		return true
	}
	return v.src != nil && v.tv.Key(w, e)
}

func (v *largeTextView) beginGoto(w *host.Window) {
	if v.src == nil {
		v.note = "尚无文本可跳转"
		if w != nil {
			w.Invalidate()
		}
		return
	}
	v.gotoMode = true
	v.edit.Value = ""
	v.edit.Placeholder = "跳转到行（1 起算）"
	v.edit.RequestFocus()
	v.note = fmt.Sprintf("输入 1–%d 的逻辑行号后回车", v.src.Len())
	if w != nil {
		w.Invalidate()
	}
}

func (v *largeTextView) exitGoto() {
	if !v.gotoMode {
		return
	}
	v.gotoMode = false
	v.edit.Placeholder = "查找文本（Ctrl+F）"
	v.edit.Value = v.tv.SearchQuery()
}

func (v *largeTextView) submitGoto(w *host.Window) {
	if v.src == nil {
		return
	}
	n := v.src.Len()
	raw := strings.TrimSpace(v.edit.Value)
	line, err := strconv.Atoi(raw)
	if err != nil || line < 1 || line > n {
		if n == 0 {
			v.note = "文件没有逻辑行，无法跳转"
		} else {
			v.note = fmt.Sprintf("行号无效：请输入 1–%d（当前位置保留）", n)
		}
		if w != nil {
			w.Invalidate()
		}
		return
	}
	if !v.tv.JumpToLine(line) {
		v.note = fmt.Sprintf("行号无效：请输入 1–%d（当前位置保留）", n)
	} else {
		v.note = fmt.Sprintf("已跳转到第 %d 行", line)
		v.exitGoto()
	}
	if w != nil {
		w.Invalidate()
	}
}
func (v *largeTextView) Wheel(pt gfx.Point, delta int) { v.tv.Wheel(pt, delta) }
func (v *largeTextView) Drag(id host.WidgetID, _ host.CommandID, pt gfx.Point, start bool) bool {
	if v.tv.IsScrollBar(id) {
		return v.tv.Drag(pt.Y, start)
	}
	if v.tv.IsHScrollBar(id) {
		return v.tv.HDrag(pt.X, start)
	}
	return false
}

// DragPress handles scrollbar drags first (never stolen by character drag),
// then claim-character-selection, and line mode falls back to Click/Activate.
func (v *largeTextView) DragPress(w *host.Window, id host.WidgetID, _ host.CommandID, pt gfx.Point, start bool) bool {
	if v.tv.IsScrollBar(id) {
		return v.tv.Drag(pt.Y, start)
	}
	if v.tv.IsHScrollBar(id) {
		return v.tv.HDrag(pt.X, start)
	}
	if !v.tv.CharacterSelectionEnabled() {
		return false
	}
	if start {
		info := w.PressInfo()
		if !v.tv.PointerDown(id, pt, info.Shift) {
			return false
		}
		v.note = ""
		return true
	}
	v.tv.PointerDrag(pt)
	return true
}

func (v *largeTextView) selected() (largeTextRange, bool) {
	a, b := v.tv.Anchor, v.tv.Active
	if v.src == nil || a < 0 || b < 0 || max(a, b) >= v.src.Len() {
		return largeTextRange{}, false
	}
	return largeTextRange{v.src, min(a, b), max(a, b)}, true
}
func (v *largeTextView) Copy(w *host.Window, _ host.WidgetID, _ host.CommandID) {
	v.copyRange(w, false)
}
func (v *largeTextView) copyRange(w *host.Window, all bool) {
	if v.copyPending || v.copy == nil || v.src == nil {
		return
	}
	src := v.src
	var charRange widget.CharacterRange
	hasChar := false
	if !all {
		charRange, hasChar = v.tv.CharacterRange(src)
	}
	var r largeTextRange
	if all {
		r = largeTextRange{src, -1, -1}
	} else if !hasChar {
		var ok bool
		r, ok = v.selected()
		if !ok {
			v.note = "请先选择字符范围或行"
			return
		}
	}
	v.copyPending = true
	v.note = "正在复制…"
	go func() {
		var text string
		var fits bool
		if hasChar {
			var truncated bool
			text, truncated = widget.CharacterRangeTextBounded(src, charRange, largeTextCopyLimit)
			fits = !truncated
		} else {
			text, fits = r.copyText(v.ctx)
		}
		postText(v.ctx, w, func() {
			v.copyPending = false
			if !fits {
				v.note = "内容超过 4 MiB，请使用导出"
				return
			}
			if text == "" {
				v.note = "内容为空"
				return
			}
			v.copyPending = true
			done := func(err error) {
				if v.ctx.Err() != nil {
					return
				}
				v.copyPending = false
				v.note = "已复制选区"
				if all {
					v.note = "已复制全部"
				}
				if err != nil {
					v.note = "复制失败，请稍后重试"
				}
				w.Invalidate()
			}
			if err := v.copy(text, done); err != nil {
				done(err)
			}
		})
	}()
}

func (v *largeTextView) save(w *host.Window, all bool) {
	if v.export != nil || v.src == nil || v.choose == nil {
		return
	}
	src := v.src
	var charRange widget.CharacterRange
	hasChar := false
	if !all {
		charRange, hasChar = v.tv.CharacterRange(src)
	}
	var r largeTextRange
	if all {
		r = largeTextRange{src, -1, -1}
	} else if !hasChar {
		var ok bool
		r, ok = v.selected()
		if !ok {
			v.note = "请先选择要导出的字符范围或行"
			return
		}
	}
	path, ok, err := v.choose(host.FileDialog{Title: "导出文本 · " + v.scope, Name: "text.txt", DefaultExt: "txt", Save: true, Filters: append([]host.FileFilter{{Name: "UTF-8 文本", Pattern: "*.txt"}}, allFilesFilter()...)})
	if v.ctx.Err() != nil {
		return
	}
	if err != nil {
		v.note = "无法选择保存路径"
		return
	}
	if !ok || path == "" {
		v.note = "已取消导出"
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	job := &textExport{cancel: cancel, done: make(chan struct{})}
	v.export = job
	v.note = "正在导出…"
	go func() {
		defer close(job.done)
		defer cancel()
		err := saveLargeText(path, func(dst io.Writer) error {
			if hasChar {
				_, err := widget.WriteCharacterRangeTo(ctx, dst, src, charRange, widget.SelectionWriteOptions{})
				return err
			}
			return r.write(ctx, dst)
		}, func() bool { return ctx.Err() == nil && job.claimed.CompareAndSwap(false, true) })
		postText(v.ctx, w, func() {
			if v.export != job {
				return
			}
			v.export = nil
			switch {
			case errors.Is(err, context.Canceled):
				v.note = "已取消导出"
			case err != nil:
				v.note = "导出失败，请检查目录权限或磁盘空间"
			default:
				v.note = "已导出文本"
			}
		})
	}()
}
