package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type commandPalettePage struct {
	p                    CommandPalette
	items                []CommandItem
	submitCmd, cancelCmd host.CommandID
	executed             host.CommandID
	got                  []host.CommandID
}

func (v *commandPalettePage) Draw(f *host.Frame) {
	v.p.Draw(f, f.ID(1), v.submitCmd, v.cancelCmd, f.Bounds, v.items)
}

func (v *commandPalettePage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	switch cmd {
	case v.submitCmd:
		if it, ok := v.p.Submit(); ok {
			v.executed = it.Command
		}
	case v.cancelCmd:
		v.p.Close()
	default:
		if v.p.Open {
			v.executed = cmd
			v.p.Close()
		}
	}
}

func (v *commandPalettePage) Key(_ *host.Window, ev host.KeyEvent) bool {
	cmd, handled := v.p.HandleKey(ev)
	if handled && cmd != 0 {
		v.executed = cmd
	}
	return handled
}

func TestCommandPaletteFilterNavigateAndExecute(t *testing.T) {
	base := []CommandItem{
		{Command: 11, Title: "Save File", Category: "File", Shortcut: "Ctrl+S"},
		{Command: 12, Title: "Open Settings", Category: "System", Shortcut: "Ctrl+,"},
		{Command: 13, Title: "Deploy Production", Category: "Deploy", Shortcut: "Ctrl+D"},
		{Command: 14, Title: "Run Tests", Category: "Development", Shortcut: "Ctrl+T"},
		{Command: 15, Title: "Toggle Fullscreen", Category: "View", Shortcut: "F11"},
		{Command: 16, Title: "Deploy Preview", Category: "Deploy"},
	}
	if got := filterCommands(base, "DEPLOY"); len(got) != 2 || got[0].Command != 13 || got[1].Command != 16 {
		t.Fatalf("substring filter = %+v", got)
	}
	if got := filterCommands(base, "rts"); len(got) != 1 || got[0].Command != 14 {
		t.Fatalf("subsequence filter = %+v", got)
	}
	if got := filterCommands(base, "sys"); len(got) != 1 || got[0].Command != 12 {
		t.Fatalf("category filter = %+v", got)
	}

	v := &commandPalettePage{items: base, submitCmd: 701, cancelCmd: 702}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 760, Height: 520}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 {
			t.Fatal("missing palette window")
		}
		v.p.Show()
		w.Invalidate()
		if w.Snapshot() == nil || !v.p.Open || len(v.p.filtered) != len(base) {
			t.Fatal("show did not build full list")
		}
		edit := win32.Focus()
		if edit == 0 || edit == h || v.p.Search.Submit != 701 || v.p.Search.Cancel != 702 {
			t.Fatalf("palette edit focus/bind: %x submit=%d cancel=%d", edit, v.p.Search.Submit, v.p.Search.Cancel)
		}
		win32.SetText(edit, "deploy")
		w.Snapshot()
		if len(v.p.filtered) != 2 || v.p.selected != 0 {
			t.Fatalf("filtered = %+v selected=%d", v.p.filtered, v.p.selected)
		}
		win32.Send(edit, 0x10d, 0, 0) // IME candidate navigation must stay in the EDIT.
		win32.Send(edit, 0x100, 40, 0)
		win32.Send(edit, 0x10e, 0, 0)
		if v.p.selected != 0 {
			t.Fatal("composition moved the command selection")
		}
		win32.Send(edit, 0x100, 40, 0)
		if v.p.selected != 1 {
			t.Fatalf("down move selected=%d", v.p.selected)
		}
		if it, ok := v.p.SelectedItem(); !ok || it.Command != 16 {
			t.Fatalf("selected item = %+v %v", it, ok)
		}
		win32.Send(edit, 0x100, 13, 0)
		w.Snapshot()
		if v.p.Open || v.executed != 16 {
			t.Fatalf("submit: open=%v executed=%d got=%v", v.p.Open, v.executed, v.got)
		}

		v.p.Show()
		w.Invalidate()
		if w.Snapshot() == nil || v.p.Search.Value != "" || len(v.p.filtered) != len(base) {
			t.Fatal("second Show did not reset search")
		}
		edit = win32.Focus()
		if edit == 0 || edit == h {
			t.Fatal("second Show lost focus")
		}
		win32.Send(edit, 0x100, 27, 0)
		w.Snapshot()
		if v.p.Open {
			t.Fatal("Search.Cancel did not close palette")
		}

		v.p.Show()
		w.Invalidate()
		w.Snapshot()
		cmd, ok := v.p.HandleKey(host.KeyEvent{Key: 40})
		if !ok || cmd != 0 || v.p.selected != 1 {
			t.Fatalf("HandleKey down: cmd=%d ok=%v selected=%d", cmd, ok, v.p.selected)
		}
		cmd, ok = v.p.HandleKey(host.KeyEvent{Key: 13})
		if !ok || cmd != base[1].Command || v.p.Open {
			t.Fatalf("HandleKey enter: cmd=%d ok=%v open=%v", cmd, ok, v.p.Open)
		}

		big := make([]CommandItem, 200)
		for i := range big {
			big[i] = CommandItem{Command: host.CommandID(1000 + i), Title: "批量命令"}
		}
		v.items = big
		v.p.Show()
		w.Invalidate()
		if w.Snapshot() == nil || len(v.p.filtered) != len(big) {
			t.Fatal("large virtual list did not render")
		}
		if !v.p.Move(120) || v.p.scroll.Offset <= 0 {
			t.Fatalf("virtual scroll did not follow selection: %d", v.p.scroll.Offset)
		}
		if w.Snapshot() == nil {
			t.Fatal("virtual scroll frame failed")
		}
		if slices.Contains(v.got, host.CommandID(0)) {
			t.Fatal("zero command was dispatched")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
