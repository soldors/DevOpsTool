package widget

import (
	"context"
	"time"

	"github.com/soldors/winui/host"
)

// PageLoader owns the latest request for one table. Call its methods
// on its window's UI thread. Do not copy a loader in use.
type PageLoader struct {
	cancel    context.CancelFunc
	ownerDone <-chan struct{}
}

// Loading reports whether the latest request is waiting for fetch or UI
// delivery. Read the window signal directly: the cancellation goroutine
// must never mutate the loader or clear a newer request.
func (p *PageLoader) Loading() bool {
	select {
	case <-p.ownerDone:
		return false
	default:
		return p.cancel != nil
	}
}

// Cancel discards both in-flight and already posted results.
func (p *PageLoader) Cancel() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
		p.ownerDone = nil
	}
}

// Load replaces the previous request. fetch must honor cancellation and
// return a self-contained page, with row indices starting at zero. It runs
// off the UI thread. apply receives the page, its length and error on the
// UI thread, unless superseded, cancelled or the window has closed.
func (p *PageLoader) Load(w *host.Window, offset, limit int,
	fetch func(context.Context, int, int) (TableRows, int, error),
	apply func(TableRows, int, error)) bool {
	if w == nil || offset < 0 || limit < 1 || fetch == nil || apply == nil {
		return false
	}
	select {
	case <-w.Done():
		return false
	default:
	}
	p.Cancel()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.ownerDone = w.Done()
	go func() {
		select {
		case <-w.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		if ctx.Err() != nil {
			return
		}
		page, n, err := fetch(ctx, offset, limit)
		deliver := func() {
			if ctx.Err() != nil {
				return
			}
			p.Cancel()
			apply(page, n, err)
			w.Invalidate()
		}
		// A full UI task queue is transient. Only the latest request retries.
		for ctx.Err() == nil {
			if w.Post(deliver) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(16 * time.Millisecond):
			}
		}
	}()
	return true
}
