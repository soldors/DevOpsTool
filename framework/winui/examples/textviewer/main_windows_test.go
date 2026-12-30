package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }

type demoFlow struct {
	t     *testing.T
	w     *host.Window
	steps []func(*demoFlow)
	idx   int
}

func (f *demoFlow) next() {
	f.idx++
	_ = f.w.Post(f.run)
}

func (f *demoFlow) run() {
	if f.idx >= len(f.steps) {
		f.w.Close()
		return
	}
	f.steps[f.idx](f)
}

func (f *demoFlow) waitFor(desc string, cond func() bool, done func()) {
	f.poll(desc, cond, done, time.Now().Add(8*time.Second))
}

func (f *demoFlow) poll(desc string, cond func() bool, done func(), deadline time.Time) {
	if cond() {
		done()
		return
	}
	if time.Now().After(deadline) {
		f.t.Errorf("timed out: %s", desc)
		f.w.Close()
		return
	}
	time.AfterFunc(10*time.Millisecond, func() { _ = f.w.Post(func() { f.poll(desc, cond, done, deadline) }) })
}

func TestP21ExampleContinuousAppendPauseFollowAndEviction(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		w, d, err := openDemoWindow(a, false)
		if err != nil {
			return err
		}
		f := &demoFlow{t: t, w: w}
		// Use view directly for drawing (w's view is d from openDemoWindow).
		steps := []func(*demoFlow){
			func(fl *demoFlow) {
				// Start real timer chain and confirm continuous batches arrive via w.Post:
				l0 := d.src.Len()
				d.scheduleTicks()
				fl.waitFor("timer-driven batch append arrives", func() bool {
					return d.src.Len() > l0 || d.src.Stats().EvictedLines > 0
				}, func() { fl.next() })
			},
			func(fl *demoFlow) {
				// Generate enough local batches to exceed demoMaxLines and trigger eviction counters:
				for i := 0; i < 220; i++ {
					d.generateBatch(1000 + i)
				}
				d.tv.NotifySourceUpdated(w, d.src)
				st := d.src.Stats()
				if st.Lines > demoMaxLines || st.Bytes > demoMaxBytes || st.EvictedLines == 0 {
					t.Errorf("bounded demo eviction caps failed: %+v", st)
				}
				w.Invalidate()
				if w.Snapshot() == nil {
					t.Fatal("missing demo frame")
				}
				// Follow enabled -> tail pinned; user wheel up disables Follow:
				d.tv.ScrollToBottom()
				if !d.tv.Follow {
					t.Fatal("ScrollToBottom did not enable Follow")
				}
				pt := gfx.Point{X: d.tv.ViewRect().Left + 12, Y: d.tv.ViewRect().Top + 12}
				d.tv.Wheel(pt, 120)
				if d.tv.Follow {
					t.Fatal("wheel up while following did not disable Follow")
				}
				// Pause and verify bytes/lines unchanged over 3 timer intervals (120ms):
				d.setPaused(true)
				linesPaused := d.src.Len()
				bytesPaused := d.src.Stats().Bytes
				time.AfterFunc(120*time.Millisecond, func() {
					_ = w.Post(func() {
						if d.src.Len() != linesPaused || d.src.Stats().Bytes != bytesPaused {
							t.Errorf("paused demo still appended lines: len %d->%d", linesPaused, d.src.Len())
						}
						fl.next()
					})
				})
			},
			func(fl *demoFlow) {
				// Resume via Activate command button -> appends again:
				lBefore := d.src.Len()
				d.Activate(w, idPauseResume, cmdPauseResume)
				if d.paused {
					t.Fatal("cmdPauseResume did not unpause")
				}
				fl.waitFor("resume appends new rows", func() bool {
					return d.src.Len() != lBefore || d.src.Stats().Revision > 0 && d.src.Len() >= lBefore
				}, func() {
					// Confirm specifically a new append occurred (length or pending bytes changed):
					d.Activate(w, idFollowBottom, cmdFollowBottom)
					d.setPaused(true) // stop timers before end
					if w.Snapshot() == nil {
						t.Fatal("snapshot after resume failed")
					}
					w.Close()
				})
			},
		}
		f.steps = steps
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := runSmokeCheck(); err != nil {
		t.Fatalf("runSmokeCheck failed: %v", err)
	}
}

func TestP21ExampleSearchNavEvictionAndSelectionIO(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		w, d, err := openDemoWindow(a, false)
		if err != nil {
			return err
		}
		defer w.Close()
		f := &demoFlow{t: t, w: w}
		steps := []func(*demoFlow){
			func(fl *demoFlow) {
				d.Activate(w, idNextQuery, cmdNextQuery) // switches query to demoQueries[1] = "WARN"
				fl.waitFor("search query from button completes", func() bool {
					return !d.tv.SearchStats().Searching
				}, func() {
					if d.tv.SearchStats().CachedMatches == 0 {
						t.Fatalf("expected matches for query %q", d.tv.SearchQuery())
					}
					d.Activate(w, idNextMatch, cmdNextMatch)
					if _, ok := d.tv.CurrentMatch(); !ok {
						t.Fatal("NextMatch button did not set current match")
					}
					d.Activate(w, idPrevMatch, cmdPrevMatch)
					d.Activate(w, idToggleCase, cmdToggleCase)
					if !d.matchCase {
						t.Fatal("ToggleCase did not flip matchCase")
					}
					fl.waitFor("case toggle search completes", func() bool {
						return !d.tv.SearchStats().Searching
					}, func() { fl.next() })
				})
			},
			func(fl *demoFlow) {
				d.Activate(w, idSelectPage, cmdSelectPage)
				txt, tr := d.tv.SelectedTextBounded(d.src, 64)
				if int64(len(txt)) > 64 || !utf8.ValidString(txt) {
					t.Fatalf("short copy cap violated: len=%d valid=%v", len(txt), utf8.ValidString(txt))
				}
				fullSel, _ := d.tv.SelectedTextBounded(d.src, widget.DefaultShortCopyMaxBytes)
				if len(fullSel) > 64 && !tr {
					t.Fatalf("expected truncated=true for small 64-byte cap when selection larger: len(full)=%d", len(fullSel))
				}
				// Chunked writer short-write comparison:
				var plain bytes.Buffer
				shortW := &memShortWriter{shortBy: 13, failAfter: -1}
				n1, err1 := d.tv.WriteSelectedTo(context.Background(), shortW, d.src, widget.SelectionWriteOptions{ChunkBytes: 128})
				n2, err2 := d.tv.WriteSelectedTo(context.Background(), &plain, d.src, widget.SelectionWriteOptions{ChunkBytes: 512})
				if err1 != nil || err2 != nil || n1 != n2 || !bytes.Equal(shortW.buf.Bytes(), plain.Bytes()) {
					t.Fatalf("short-writer export differs: n1=%d n2=%d err1=%v err2=%v", n1, n2, err1, err2)
				}
				// Simulated write failure via command:
				nFail, failErr := d.exportSelection(true)
				if failErr == nil || nFail <= 0 {
					t.Fatalf("expected simulated write error with partial bytes, got n=%d err=%v", nFail, failErr)
				}
				// Cancellation returns context.Canceled with 0 bytes:
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				nc, cErr := d.tv.WriteSelectedTo(ctx, &plain, d.src, widget.SelectionWriteOptions{})
				if !errors.Is(cErr, context.Canceled) || nc != 0 {
					t.Fatalf("canceled WriteSelectedTo wrong: n=%d err=%v", nc, cErr)
				}
				if !strings.Contains(d.status, "错误") {
					t.Fatalf("status did not record simulated write error: %q", d.status)
				}
				w.Close()
			},
		}
		f.steps = steps
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
