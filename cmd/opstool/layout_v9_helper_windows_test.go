package main

import (
	"testing"
)

// paintSessionBarForTest 仅重绘标签栏（测试辅助）。
func (d *nativeWindow) paintSessionBarForTest(t *testing.T) {
	t.Helper()
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	d.paintSessionBar(surface.dc, d.layout)
	surface.release()
}
