package host

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

type noticePage struct {
	*editPage
	show bool
	at   time.Time
}

func (p *noticePage) Draw(f *Frame) {
	p.editPage.Draw(f)
	if p.show && f.CanNotify() {
		f.Notice(p.box)
		f.WakeAt(p.at)
		f.WakeAt(p.at.Add(time.Hour))
	}
}
func TestNoticeChildAndLifetime(t *testing.T) {
	var owner *Window
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		owner = w
		n := &noticePage{editPage: v, at: time.Now().Add(time.Minute)}
		w.view = n
		cycle := func() {
			n.show = true
			s := v.redraw(t, w)
			if s.hole != v.box || w.wake != n.at {
				t.Fatalf("hole %+v wake %v", s.hole, w.wake)
			}
			win32.Send(w.hwnd, 0x113, win32.WakeID, 0)
			if !w.wake.IsZero() {
				t.Fatal("timer not stopped")
			}
			n.show = false
			if s := v.redraw(t, w); s.hole != (gfx.Rect{}) || s.hwnd != h {
				t.Fatal("child not restored")
			}
		}
		cycle()
		g, u := childHandles()
		for range 30 {
			cycle()
		}
		assertHandles(t, g, u)
		n.show = true
		v.redraw(t, w)
	})
	if !owner.wake.IsZero() || owner.hwnd != 0 {
		t.Fatal("destroy left wake timer")
	}
}

func TestFileOwnerShutdown(t *testing.T) {
	var owner *Window
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		owner = w
		w.choosingFile = true
		win32.Send(w.hwnd, wmRequestClose, w.token, 0)
		if w.hwnd == 0 || !w.closeAfterFile {
			t.Fatal("dialog lost its owner")
		}
		w.finishFileDialog()
	})
	if owner.hwnd != 0 || owner.choosingFile || owner.closeAfterFile {
		t.Fatal("deferred close failed")
	}
}

func TestFileDialogIsolation(t *testing.T) {
	if _, isolated := os.LookupEnv(marker); !isolated {
		t.Fatal("test requires an isolated desktop")
	}
	check := func(ok bool, err error) {
		t.Helper()
		if ok || err == nil || !strings.Contains(err.Error(), "disabled during checks") {
			t.Fatalf("dialog did not reject isolated desktop: ok=%t err=%v", ok, err)
		}
	}
	var w Window
	_, ok, err := w.ChooseFiles(FileDialog{})
	check(ok, err)
	if _, ok, err := w.ChooseFiles(FileDialog{Save: true}); ok || err != errMultiSave || w.choosingFile {
		t.Fatal("multi save changed owner state")
	}
	_, ok, err = ChooseFileForOwner(0, FileDialog{Save: true})
	check(ok, err)
	_, ok, err = ChooseFilesForOwner(0, FileDialog{})
	check(ok, err)
	_, ok, err = ChooseFilesForOwner(0, FileDialog{Save: true})
	check(ok, err)
	_, ok, err = ChooseFolderForOwner(0, "目录")
	check(ok, err)
	opts := FileDialog{Title: "导出", Directory: "目录", Name: "备份", DefaultExt: "json", Filters: []FileFilter{{"备份", "*.json"}}, Save: true, NoOverwritePrompt: true}.options()
	if !opts.Save || !opts.NoOverwritePrompt || opts.DefaultExt != "json" || opts.Title != "导出" || opts.Directory != "目录" || opts.Name != "备份" || len(opts.Filters) != 1 || opts.Filters[0].Pattern != "*.json" {
		t.Fatal(opts)
	}
}
