package win32

import "sync/atomic"

// PaintMetrics is an in-module diagnostic snapshot for tests and benchmarks.
// It is not part of the public WinUI API: production callers never observe
// per-frame counters, and no cache or rendering decision reads them.
type PaintMetrics struct {
	Frames          int64
	FullFrames      int64
	PartialFrames   int64
	FullPixels      int64
	PaintedPixels   int64
	PresentedPixels int64
	MeasureCalls    int64
	MeasureMisses   int64
}

var paintMetrics struct {
	enabled                           atomic.Bool
	frames, fullFrames, partialFrames atomic.Int64
	fullPixels, paintedPixels         atomic.Int64
	presentedPixels                   atomic.Int64
	measureCalls, measureMisses       atomic.Int64
}

// ResetPaintMetrics clears the diagnostic counters before one measured run.
func ResetPaintMetrics() {
	paintMetrics.frames.Store(0)
	paintMetrics.fullFrames.Store(0)
	paintMetrics.partialFrames.Store(0)
	paintMetrics.fullPixels.Store(0)
	paintMetrics.paintedPixels.Store(0)
	paintMetrics.presentedPixels.Store(0)
	paintMetrics.measureCalls.Store(0)
	paintMetrics.measureMisses.Store(0)
	paintMetrics.enabled.Store(true)
}

// PaintMetricsSnapshot reads the diagnostic counters atomically.
func PaintMetricsSnapshot() PaintMetrics {
	return PaintMetrics{
		Frames:          paintMetrics.frames.Load(),
		FullFrames:      paintMetrics.fullFrames.Load(),
		PartialFrames:   paintMetrics.partialFrames.Load(),
		FullPixels:      paintMetrics.fullPixels.Load(),
		PaintedPixels:   paintMetrics.paintedPixels.Load(),
		PresentedPixels: paintMetrics.presentedPixels.Load(),
		MeasureCalls:    paintMetrics.measureCalls.Load(),
		MeasureMisses:   paintMetrics.measureMisses.Load(),
	}
}

// RecordPaintFrame counts one completed host frame. FullPixels is the client
// area; PaintedPixels is the area surviving the paint clip; PresentedPixels is
// the area copied by Present (zero for an offscreen snapshot frame).
func RecordPaintFrame(full bool, fullPixels, paintedPixels, presentedPixels int64) {
	if !paintMetrics.enabled.Load() {
		return
	}
	paintMetrics.frames.Add(1)
	if full {
		paintMetrics.fullFrames.Add(1)
	} else {
		paintMetrics.partialFrames.Add(1)
	}
	paintMetrics.fullPixels.Add(fullPixels)
	paintMetrics.paintedPixels.Add(paintedPixels)
	paintMetrics.presentedPixels.Add(presentedPixels)
}

// RecordMeasure counts one font measurement request. miss reports whether it
// reached GDI (the cached path records a hit as miss=false).
func RecordMeasure(miss bool) {
	if !paintMetrics.enabled.Load() {
		return
	}
	paintMetrics.measureCalls.Add(1)
	if miss {
		paintMetrics.measureMisses.Add(1)
	}
}
