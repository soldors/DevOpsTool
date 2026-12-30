package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

var (
	p18User32    = syscall.NewLazyDLL("user32.dll")
	p18SendMsg   = p18User32.NewProc("SendMessageW")
	p18GetFocus  = p18User32.NewProc("GetFocus")
	p18GetActive = p18User32.NewProc("GetActiveWindow")
)

func p18LP(pt gfx.Point) uintptr {
	return uintptr(uint16(int16(pt.X))) | uintptr(uint16(int16(pt.Y)))<<16
}

func p18Send(h, msg, wp, lp uintptr) uintptr {
	r, _, _ := p18SendMsg.Call(h, msg, wp, lp)
	return r
}

func p18SetText(h uintptr, text string) {
	ptr, _ := syscall.UTF16PtrFromString(text)
	p18Send(h, 0x000C, 0, uintptr(unsafe.Pointer(ptr)))
}

func p18ActiveWindow() uintptr {
	h, _, _ := p18GetActive.Call()
	return h
}

func TestP18ControlsHostToCellEditEndToEnd(t *testing.T) {
	d := newDesk()
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "P18 controls edit", Width: 920, Height: 594, Theme: gfx.DefaultTheme(false)}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		d.Activate(w, 0, cellMode)
		if !d.cellMode || d.list.CellSelection == nil {
			return errP18("cell mode not enabled")
		}
		w.Invalidate()
		if w.Snapshot() == nil {
			return errP18("initial render failed")
		}
		h := p18ActiveWindow()
		if h == 0 {
			return errP18("active window not found")
		}
		rowKey := d.RowKey(1)
		r, ok := d.list.CellRect(rowKey, 2)
		if !ok {
			return errP18("editable cell not visible")
		}
		pt := gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
		// Real host messages: system-classified double click + release.
		p18Send(h, 0x203, 1, p18LP(pt))
		p18Send(h, 0x202, 0, p18LP(pt))
		if w.Snapshot() == nil {
			return errP18("edit render failed")
		}
		if !d.list.Editing() {
			return errP18("double click did not start cell edit")
		}
		er, ec := d.list.EditTarget()
		if er != rowKey || ec != 2 {
			return errP18("edit target mismatch")
		}
		editH, _, _ := p18GetFocus.Call()
		if uintptr(editH) == 0 || uintptr(editH) == h {
			return errP18("native edit not focused")
		}
		p18SetText(uintptr(editH), "平台组")
		p18Send(uintptr(editH), 0x100, 13, 0) // Enter
		if w.Snapshot() == nil {
			return errP18("post edit render failed")
		}
		if d.list.Editing() {
			return errP18("Enter did not commit edit")
		}
		if got := d.CellText(1, 2); got != "平台组" {
			return errP18("edited value not visible: " + got)
		}
		if d.edits[cellKey{Row: rowKey, Column: 2}] != "平台组" {
			return errP18("sparse edit record missing")
		}
		if len(d.notes) != 0 {
			return errP18("cell edit polluted row notes")
		}
		// Row-mode note editing remains independent from sparse cell edits.
		if d.notes == nil {
			d.notes = make(map[uint64]string)
		}
		d.notes[rowKey] = "备注保留"
		if d.CellText(1, 2) != "平台组" || d.notes[rowKey] != "备注保留" {
			return errP18("row note and cell edit collided")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type errP18 string

func (e errP18) Error() string { return string(e) }

func TestP18ControlsCopyLimitAndStreamingExport(t *testing.T) {
	d := newDesk()
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "P18 controls export", Width: 920, Height: 594, Theme: gfx.DefaultTheme(false)}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		d.Activate(w, 0, cellMode)
		w.Invalidate()
		if w.Snapshot() == nil {
			return errP18("render failed")
		}
		row0 := d.RowKey(0)
		if err := d.applyCellEdit(widget.CellTarget{Row: row0, Column: 2}, "平台组"); err != nil {
			return err
		}
		center := func(r gfx.Rect) gfx.Point { return gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2} }
		r0, ok0 := d.list.CellRect(row0, 1)
		r2, ok2 := d.list.CellRect(d.RowKey(2), 2)
		if !ok0 || !ok2 || !d.list.SelectCellAt(d, d.total(), center(r0), false) ||
			!d.list.SelectCellAt(d, d.total(), center(r2), true) {
			return errP18("selection failed")
		}
		text, rows, ncols, err := d.cellCopyText(widget.ExportTSV)
		if err != nil || rows != 3 || ncols != 2 {
			return errP18("cell copy failed: " + err.Error())
		}
		if !strings.Contains(text, "平台组") {
			return errP18("copy missing sparse edit")
		}

		// 4 MiB UTF-8 limit is enforced while streaming into the bounded builder.
		d.edits[cellKey{Row: row0, Column: 1}] = strings.Repeat("界", 1_400_000)
		rBig, _ := d.list.CellRect(row0, 1)
		if !d.list.SelectCellAt(d, d.total(), center(rBig), false) {
			return errP18("select huge edit")
		}
		if _, _, _, err := d.cellCopyText(widget.ExportTSV); err == nil || !strings.Contains(err.Error(), "流式导出") {
			return errP18("4 MiB limit error did not point to streaming export")
		}
		delete(d.edits, cellKey{Row: row0, Column: 1})
		// Restore small selection for streaming file export.
		if !d.list.SelectCellAt(d, d.total(), center(r0), false) ||
			!d.list.SelectCellAt(d, d.total(), center(r2), true) {
			return errP18("reselect failed")
		}

		dir := t.TempDir()
		target := filepath.Join(dir, "cells.csv")
		wantCopy, _, _, err := d.cellCopyText(widget.ExportCSV)
		if err != nil {
			return errP18("expected csv: " + err.Error())
		}
		if err := d.startCellExport(w, target, widget.ExportCSV); err != nil {
			return err
		}
		var poll func()
		started := time.Now()
		poll = func() {
			if !d.cellExport.Running() {
				if data, e := os.ReadFile(target); e != nil || string(data) != wantCopy {
					t.Errorf("streamed export mismatch: err=%v\ngot  %q\nwant %q", e, data, wantCopy)
				}
				if left, _ := filepath.Glob(filepath.Join(dir, ".winui-cell-export-*")); len(left) != 0 {
					t.Errorf("stream export left temp files: %v", left)
				}
				w.Close()
				return
			}
			if time.Since(started) > 3*time.Second {
				t.Errorf("stream export timeout")
				w.Close()
				return
			}
			time.AfterFunc(10*time.Millisecond, func() { _ = w.Post(poll) })
		}
		time.AfterFunc(10*time.Millisecond, func() { _ = w.Post(poll) })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
