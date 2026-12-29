package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type previewLog struct{}

func (previewLog) Len() int { return 120 }
func (previewLog) At(i int) widget.LogEntry {
	entry := widget.LogEntry{Time: fmt.Sprintf("09:%02d:%02d", i/60, i%60), Text: fmt.Sprintf("已检查第 %d 项配置", i+1)}
	if i%10 == 2 {
		entry.Level = widget.LogWarn
		entry.Text = fmt.Sprintf("第 %d 项配置有变更", i+1)
	}
	return entry
}

type textPreview struct {
	currentText host.CommandID
	nav         widget.SideNav
	log         widget.LogView
	diff        widget.DiffView
}

func (v *textPreview) initTextPreview() {
	v.currentText = showLog
	v.log.Highlight = "变更"
	var before, after strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&before, "port_%02d = %d\n", i, 8000+i)
		port := 8000 + i
		if i%4 == 2 {
			port += 100
		}
		fmt.Fprintf(&after, "port_%02d = %d\n", i, port)
	}
	v.diff.Reset(widget.ComputeDiff(before.String(), after.String()))
}

func (v *textPreview) drawTextPreview(f *host.Frame, b gfx.Rect) {
	px := f.Px
	if b.Right-b.Left >= px(600) && b.Bottom-b.Top >= px(160) {
		width := v.nav.Width(f)
		items := []widget.NavItem{
			{Command: showLog, Label: "运行日志", Icon: gfx.GlyphCheck, Badge: strconv.Itoa(previewLog{}.Len())},
			{Command: showDiff, Label: "配置文件变更记录", Icon: gfx.GlyphChevronRight, Badge: strconv.Itoa(v.diff.HunkCount())},
		}
		v.nav.Draw(f, f.ID(1), toggleNav, 0, box(b.Left, b.Top, b.Left+width, b.Bottom), items, v.currentText, nil)
		b.Left += width + px(8)
	} else {
		widget.Tabs(f, f.ID(1), box(b.Left, b.Top, b.Right, b.Top+px(30)), []widget.Tab{
			{Command: showLog, Label: "运行日志"}, {Command: showDiff, Label: "配置差异"},
		}, v.currentText)
		b.Top += px(38)
	}
	if v.currentText == showLog {
		v.log.Draw(f, f.ID(2), logRow, b, previewLog{})
	} else {
		v.diff.Draw(f, f.ID(3), diffRow, b)
	}
}
