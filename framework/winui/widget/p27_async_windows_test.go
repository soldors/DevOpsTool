package widget

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/host"
)

type p27IdleView struct{ frames int }

func (v *p27IdleView) Draw(f *host.Frame) {
	v.frames++
	f.Fill(f.Bounds, f.Theme.PageCanvas)
}
func (*p27IdleView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestP27LongLineWorkerYieldsAndCancels(t *testing.T) {
	line := strings.Repeat("x", 8<<20) + p27Token
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 2, MaxBytes: 20 << 20, MaxLineBytes: 20 << 20})
	src.AppendLine(line)
	tv := &TextView{}
	tv.search.batchBytes = 32 << 10
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 300, Height: 180}, &p27IdleView{})
		if err != nil {
			return err
		}
		start := time.Now()
		var waitStop func()
		waitStop = func() {
			if tv.SearchStats().ActiveWorkers == 0 {
				if tv.SearchStats().Searching {
					t.Error("long-line worker stopped but search flag remained")
				}
				// Stale worker deliveries must not resurrect matches after cancel.
				time.AfterFunc(15*time.Millisecond, func() {
					_ = w.Post(func() {
						if tv.SearchStats().CachedMatches != 0 || tv.SearchStats().Searching {
							t.Errorf("stale long-line result after cancel: %+v", tv.SearchStats())
						}
						w.Close()
					})
				})
				return
			}
			if time.Since(start) > 8*time.Second {
				t.Error("long-line worker did not exit after cancel")
				w.Close()
				return
			}
			time.AfterFunc(5*time.Millisecond, func() { _ = w.Post(waitStop) })
		}
		var waitBatches func()
		waitBatches = func() {
			if tv.SearchStats().ActiveWorkers == 1 && tv.search.workStats().Runs >= 2 {
				tv.CancelSearch()
				waitStop()
				return
			}
			if time.Since(start) > 5*time.Second {
				t.Error("long-line search did not yield batches")
				tv.CancelSearch()
				waitStop()
				return
			}
			time.AfterFunc(5*time.Millisecond, func() { _ = w.Post(waitBatches) })
		}
		if !w.Post(func() {
			tv.SetSearch(w, src, p27Token, true, SearchOptions{MaxMatches: 8, BatchLines: 8})
			waitBatches()
		}) {
			return errors.New("could not post long-line search start")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
