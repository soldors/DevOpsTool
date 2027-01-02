package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/soldors/winui/host"

	"example.org/loganalyzer/internal/logdata"
	"example.org/loganalyzer/internal/settings"
)

type smokeFlow struct {
	w        *host.Window
	a        *app
	dir      string
	logPath  string
	steps    []func(*smokeFlow)
	idx      int
	finished bool
	result   chan error
}

func (f *smokeFlow) start() {
	_ = f.w.Post(func() { f.run() })
}

func (f *smokeFlow) run() {
	if f.finished {
		return
	}
	if f.idx >= len(f.steps) {
		f.finish(nil)
		return
	}
	f.steps[f.idx](f)
}

func (f *smokeFlow) next() {
	f.idx++
	_ = f.w.Post(func() { f.run() })
}

func (f *smokeFlow) finish(err error) {
	if f.finished {
		return
	}
	f.finished = true
	f.a.shutdown()
	f.w.Close()
	f.result <- err
}

func (f *smokeFlow) fail(err error) {
	if err == nil {
		return
	}
	if !f.finished {
		f.finished = true
		f.a.shutdown()
		f.w.Close()
		f.result <- err
	}
}

func (f *smokeFlow) waitFor(desc string, cond func() bool, next func()) {
	f.poll(desc, cond, next, time.Now().Add(10*time.Second))
}

func (f *smokeFlow) poll(desc string, cond func() bool, next func(), deadline time.Time) {
	if f.finished {
		return
	}
	if cond() {
		next()
		return
	}
	if time.Now().After(deadline) {
		f.fail(fmt.Errorf("smoke: timeout waiting for %s", desc))
		return
	}
	time.AfterFunc(10*time.Millisecond, func() {
		_ = f.w.Post(func() { f.poll(desc, cond, next, deadline) })
	})
}

func smokeFixture() []byte {
	levels := []string{"INFO", "DEBUG", "WARN", "ERROR", "FATAL"}
	var b strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "2026-01-01T00:%02d:%02dZ %s worker=%02d 合成消息 %d", i/60, i%60, levels[i%len(levels)], i%7, i)
		if i%30 == 0 {
			b.WriteString(" needle")
		}
		if i == 5 {
			b.WriteString(" Needle")
		}
		if i%2 == 0 {
			b.WriteString("\r\n")
		} else {
			b.WriteString("\n")
		}
	}
	b.WriteString("ERROR ")
	b.WriteString(strings.Repeat("x", 70000))
	b.WriteString(" needle_tail\n")
	return []byte(b.String())
}

func runSmoke() error {
	dir, err := os.MkdirTemp("", "p37-smoke-*")
	if err != nil {
		return errors.New("smoke: temporary directory unavailable")
	}
	defer os.RemoveAll(dir)
	settingsPath := filepath.Join(dir, "settings.json")
	logPath := filepath.Join(dir, "synthetic.log")
	if err := os.WriteFile(logPath, smokeFixture(), 0o600); err != nil {
		return errors.New("smoke: synthetic log unavailable")
	}
	result := make(chan error, 1)
	var ap *app
	runErr := host.Run(func(h *host.App) error {
		ap = newApp(settingsPath)
		w, err := openMainWindow(h, ap)
		if err != nil {
			return err
		}
		f := &smokeFlow{w: w, a: ap, dir: dir, logPath: logPath, result: result}
		f.steps = []func(*smokeFlow){
			func(f *smokeFlow) {
				if f.a.source != nil {
					f.fail(errors.New("smoke: expected empty initial state"))
					return
				}
				if f.w.Snapshot() == nil {
					f.fail(errors.New("smoke: initial snapshot missing"))
					return
				}
				f.a.openPath(f.w, f.logPath)
				f.waitFor("initial page and index", func() bool {
					return f.a.source != nil && f.a.indexDone && !f.a.pageLoading && len(f.a.lines) > 0 && f.a.totalItems == 121
				}, f.next)
			},
			func(f *smokeFlow) {
				if len(f.a.lines) != 100 || f.a.page != 1 || f.a.totalItems != 121 {
					f.fail(fmt.Errorf("smoke: first page state page=%d lines=%d total=%d", f.a.page, len(f.a.lines), f.a.totalItems))
					return
				}
				if f.w.Snapshot() == nil {
					f.fail(errors.New("smoke: page snapshot missing"))
					return
				}
				f.a.Activate(f.w, 0, cmdNextPage)
				f.waitFor("page two", func() bool {
					return !f.a.pageLoading && f.a.page == 2 && len(f.a.lines) == 21
				}, f.next)
			},
			func(f *smokeFlow) {
				if f.a.lines[0].Number != 101 {
					f.fail(fmt.Errorf("smoke: page two starts at line %d", f.a.lines[0].Number))
					return
				}
				f.a.searchEdit.Value = "needle"
				f.a.Activate(f.w, 0, cmdSearch)
				f.waitFor("full-text search", func() bool {
					return !f.a.filterScanning && !f.a.pageLoading && f.a.filter != nil && f.a.filter.Done
				}, f.next)
			},
			func(f *smokeFlow) {
				if f.a.filter.Matches != 6 || f.a.page != 1 || len(f.a.lines) != 6 {
					f.fail(fmt.Errorf("smoke: search matches=%d page=%d lines=%d", f.a.filter.Matches, f.a.page, len(f.a.lines)))
					return
				}
				if !f.a.selectLine(121) {
					f.fail(errors.New("smoke: long-line match not on first page"))
					return
				}
				if f.w.Snapshot() == nil || f.a.lastDetailRect.Right <= f.a.lastDetailRect.Left {
					f.fail(errors.New("smoke: detail pane did not render"))
					return
				}
				if !f.a.selectedLineData.Truncated || len(f.a.selectedLineData.Text) > logdata.DefaultPreviewLimit {
					f.fail(errors.New("smoke: long-line preview truncation missing"))
					return
				}
				f.a.Activate(f.w, 0, cmdToggleCase)
				f.waitFor("case-sensitive search", func() bool {
					return !f.a.filterScanning && !f.a.pageLoading && f.a.filter != nil &&
						f.a.filter.Done && f.a.filter.Query.MatchCase
				}, f.next)
			},
			func(f *smokeFlow) {
				if f.a.filter.Matches != 5 {
					f.fail(fmt.Errorf("smoke: case-sensitive matches=%d", f.a.filter.Matches))
					return
				}
				if f.w.Snapshot() == nil {
					f.fail(errors.New("smoke: filtered snapshot missing"))
					return
				}
				f.a.Activate(f.w, 0, cmdClearFilter)
				f.waitFor("clear filter", func() bool {
					return f.a.appliedQuery.IsEmpty() && !f.a.pageLoading && len(f.a.lines) == 100
				}, func() {
					f.a.Activate(f.w, 0, cmdLevelError)
					f.waitFor("ERROR level filter", func() bool {
						return !f.a.filterScanning && !f.a.pageLoading && f.a.filter != nil &&
							f.a.filter.Done && f.a.appliedQuery.Level == logdata.FilterError
					}, f.next)
				})
			},
			func(f *smokeFlow) {
				if f.a.filter.Matches != 25 || len(f.a.lines) != 25 {
					f.fail(fmt.Errorf("smoke: ERROR filter matches=%d lines=%d", f.a.filter.Matches, len(f.a.lines)))
					return
				}
				for _, l := range f.a.lines {
					if l.Level != logdata.LevelError {
						f.fail(errors.New("smoke: non-ERROR line in filtered page"))
						return
					}
				}
				if f.w.Snapshot() == nil {
					f.fail(errors.New("smoke: error-filter snapshot missing"))
					return
				}
				f.a.Activate(f.w, 0, cmdTheme)
				if f.a.settings.Theme != "dark" {
					f.fail(errors.New("smoke: theme toggle did not switch to dark"))
					return
				}
				loaded, err := settings.Load(f.a.settingsPath)
				if err != nil || loaded.Theme != "dark" {
					f.fail(errors.New("smoke: theme setting was not persisted"))
					return
				}
				if f.w.Snapshot() == nil {
					f.fail(errors.New("smoke: dark theme snapshot missing"))
					return
				}
				f.a.startExport(f.w, filepath.Join(f.dir, "filtered.log"), logdata.FormatRaw, false)
				f.waitFor("raw export", func() bool {
					return !f.a.exportBusy && f.a.exportMsg != "" && !f.a.exportDanger
				}, f.next)
			},
			func(f *smokeFlow) {
				raw, err := os.ReadFile(filepath.Join(f.dir, "filtered.log"))
				if err != nil || len(raw) <= 70000 || bytes.Count(raw, []byte("\n")) != 25 {
					f.fail(errors.New("smoke: raw export content or line count wrong"))
					return
				}
				f.a.startExport(f.w, filepath.Join(f.dir, "filtered.csv"), logdata.FormatCSV, false)
				f.waitFor("csv export", func() bool {
					return !f.a.exportBusy && f.a.exportMsg != "" && !f.a.exportDanger
				}, f.next)
			},
			func(f *smokeFlow) {
				csvFile, err := os.Open(filepath.Join(f.dir, "filtered.csv"))
				if err != nil {
					f.fail(errors.New("smoke: csv export missing"))
					return
				}
				rows, err := csv.NewReader(csvFile).ReadAll()
				_ = csvFile.Close()
				if err != nil || len(rows) != 26 || len(rows[0]) != 3 || rows[0][0] != "line" {
					f.fail(errors.New("smoke: csv header or row count wrong"))
					return
				}
				longSeen := false
				for _, row := range rows[1:] {
					if len(row) == 3 && row[0] == "121" && len(row[2]) > 70000 && row[1] == "ERROR" {
						longSeen = true
					}
				}
				if !longSeen {
					f.fail(errors.New("smoke: csv long record was truncated or mislabeled"))
					return
				}
				f.a.Activate(f.w, 0, cmdSettings)
				if !f.a.settingsOpen || f.w.Snapshot() == nil {
					f.fail(errors.New("smoke: settings panel did not open"))
					return
				}
				f.a.Activate(f.w, 0, cmdSettingsDefaults)
				f.a.Activate(f.w, 0, cmdSettingsClose)
				if f.a.settingsOpen || f.a.settings.Theme != "dark" {
					f.fail(errors.New("smoke: closing settings changed active theme"))
					return
				}
				f.finish(nil)
			},
		}
		f.start()
		return nil
	})
	if runErr != nil {
		return runErr
	}
	resErr := <-result
	if ap != nil {
		if !ap.waitWorkers(5 * time.Second) {
			if resErr == nil {
				return errors.New("smoke: workers did not stop after close")
			}
		}
		if resErr == nil && (!ap.closed || ap.source != nil) {
			return errors.New("smoke: close did not release file resources")
		}
	}
	return resErr
}
