package widget

import (
	"errors"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// SearchBox is a debounced search field. Keep one value per widget.
type SearchBox struct {
	Edit       host.Edit
	Delay      time.Duration // <=0 defaults to 250ms
	lastText   string
	dirtySince time.Time
	committed  string
}

func (s *SearchBox) delay() time.Duration {
	if s == nil || s.Delay <= 0 {
		return 250 * time.Millisecond
	}
	return s.Delay
}

// Draw paints the search shell with a leading magnifier and a clear button
// when non-empty. Text is committed after Delay without a background
// goroutine: WakeAt schedules a frame and Draw returns changed once.
func (s *SearchBox) Draw(f *host.Frame, id host.WidgetID, clearCmd host.CommandID, r, viewport gfx.Rect) (changed bool, err error) {
	if s == nil {
		return false, errors.New("winui: missing search box")
	}
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return false, nil
	}
	if id == 0 {
		return false, errors.New("winui: search box requires a widget id")
	}
	c, px := f.Theme, f.Px
	font := f.Fonts.Font(gfx.FontBody)
	_, line := font.MeasureText(f.DC, "输入")
	top := (r.Top + r.Bottom - line) / 2
	textLeft := r.Left + px(29)
	textRight := r.Right - px(10)
	hasValue := s.Edit.Value != ""
	if hasValue && clearCmd != 0 {
		textRight -= px(22)
	}
	if textRight < textLeft {
		textRight = textLeft
	}
	box := rect(textLeft, top, textRight, top+line)
	clip := intersectField(inset(r, 1), viewport)
	state, err := f.Edit(id, &s.Edit, box, clip)
	edge := c.Border
	if state.Focused {
		edge = c.Accent
	}
	if err != nil {
		edge = c.Danger
	}
	Panel(f, intersectField(r, viewport), px(7), edge, c.Search)

	iconInk := c.Muted
	if state.Focused {
		iconInk = c.Accent
	}
	center := gfx.Point{X: r.Left + px(15), Y: (r.Top + r.Bottom) / 2}
	rad := min(px(5), max(2, (r.Bottom-r.Top)/6))
	f.Raster.Circle(f.DC, center, rad, iconInk, float32(max(1, px(1))))
	f.Raster.Line(f.DC,
		gfx.Point{X: center.X + rad - 1, Y: center.Y + rad - 1},
		gfx.Point{X: center.X + rad + px(4), Y: center.Y + rad + px(4)},
		iconInk, float32(max(1, px(1))))

	if hasValue && clearCmd != 0 {
		btn := rect(r.Right-px(26), r.Top, r.Right-px(2), r.Bottom)
		visible := intersectField(btn, viewport)
		if visible.Right > visible.Left && visible.Bottom > visible.Top {
			clearState := f.Hit(host.HashID(id, 2), clearCmd, visible)
			ink := c.Muted
			if clearState.Hovered || clearState.Focused {
				ink = c.AccentText
				mid := gfx.Point{X: (btn.Left + btn.Right) / 2, Y: (btn.Top + btn.Bottom) / 2}
				f.Raster.Circle(f.DC, mid, max(1, px(8)), c.Hover, 0)
			}
			if clearState.Pressed {
				ink = c.AccentPressed
			}
			f.Cursor(btn, host.CursorHand)
			d := min(px(6), max(3, (btn.Right-btn.Left)/4))
			x, y := (btn.Left+btn.Right)/2, (btn.Top+btn.Bottom)/2
			f.Raster.Glyph(f.DC, rect(x-d, y-d, x+d, y+d), gfx.GlyphClose, ink)
		}
	}
	if err != nil {
		return false, err
	}

	now, text := time.Now(), s.Edit.Value
	if text != s.lastText {
		s.lastText = text
		if text != s.committed {
			s.dirtySince = now
		} else {
			s.dirtySince = time.Time{}
		}
	}
	if !s.dirtySince.IsZero() {
		deadline := s.dirtySince.Add(s.delay())
		if now.Before(deadline) {
			// If an earlier wake is still pending, WakeAt ignores this later
			// deadline; the old timer invalidates again and this runs again.
			f.WakeAt(deadline)
		} else {
			s.dirtySince = time.Time{}
			if text != s.committed {
				s.committed = text
				return true, nil
			}
		}
	}
	return false, nil
}

// Flush commits the current text immediately, skipping the debounce timer.
func (s *SearchBox) Flush() (string, bool) {
	if s == nil {
		return "", false
	}
	text := s.Edit.Value
	s.lastText = text
	s.dirtySince = time.Time{}
	if text == s.committed {
		return text, false
	}
	s.committed = text
	return text, true
}

// Clear empties the field, resets pending debounce state and returns whether
// the visible value changed.
func (s *SearchBox) Clear() bool {
	if s == nil {
		return false
	}
	changed := s.Edit.Value != "" || s.committed != ""
	s.Edit.Value = ""
	s.lastText = ""
	s.dirtySince = time.Time{}
	s.committed = ""
	s.Edit.RequestFocus()
	return changed
}

// PathField combines a text field with a trailing browse button. Keep one
// value for the lifetime of the form.
type PathField struct {
	Edit        host.Edit
	ButtonLabel string // default "浏览…"
	Folder      bool   // true calls ChooseFolder, false calls ChooseFile
	Dialog      host.FileDialog
}

func (p *PathField) buttonLabel() string {
	if p == nil || strings.TrimSpace(p.ButtonLabel) == "" {
		return "浏览…"
	}
	return p.ButtonLabel
}

// Draw mounts the native text field and a same-height secondary browse
// button on the right. viewport is the surrounding ScrollView viewport.
func (p *PathField) Draw(f *host.Frame, id host.WidgetID, browseCmd host.CommandID, r, viewport gfx.Rect) error {
	if p == nil {
		return errors.New("winui: missing path field")
	}
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return nil
	}
	if id == 0 {
		return errors.New("winui: path field requires a widget id")
	}
	label := p.buttonLabel()
	tw, _ := f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, label)
	bw := min(f.Px(120), max(f.Px(56), tw+f.Px(24)))
	gap := f.Px(6)
	showButton := browseCmd != 0 && r.Right-r.Left >= bw+gap+f.Px(52)
	editR := r
	if showButton {
		editR.Right = r.Right - bw - gap
	}
	var err error
	if editR.Right > editR.Left {
		_, err = TextFieldIn(f, host.HashID(id, 1), &p.Edit, editR, viewport)
	} else {
		err = errors.New("winui: path field has no room")
	}
	if showButton {
		btn := rect(r.Right-bw, r.Top, r.Right, r.Bottom)
		visible := intersectField(btn, viewport)
		if visible.Right > visible.Left && visible.Bottom > visible.Top {
			Button(f, id, browseCmd, visible, label, 0)
		}
	}
	return err
}

// Browse opens the configured system chooser and fills Edit after success.
// It must be called from Activate. A nil window is rejected without mutation.
func (p *PathField) Browse(w *host.Window) (string, bool, error) {
	if p == nil {
		return "", false, errors.New("winui: missing path field")
	}
	if w == nil {
		return "", false, errors.New("winui: path field needs a window")
	}
	var path string
	var ok bool
	var err error
	if p.Folder {
		title := p.Dialog.Title
		if strings.TrimSpace(title) == "" {
			title = "选择文件夹"
		}
		path, ok, err = w.ChooseFolder(title)
	} else {
		path, ok, err = w.ChooseFile(p.Dialog)
	}
	if err != nil || !ok {
		return path, ok, err
	}
	p.Edit.Value = path
	return path, true, nil
}

// AcceptDrop fills the first dropped path when a view forwards DropView
// paths. It returns whether a path was accepted.
func (p *PathField) AcceptDrop(paths []string) bool {
	if p == nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return false
	}
	p.Edit.Value = paths[0]
	return true
}
