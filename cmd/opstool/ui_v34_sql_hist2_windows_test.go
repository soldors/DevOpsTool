package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v34hist(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.app.currentSession().assetID = "orders-prod"
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功", status: statusDone, rows: 12, target: "orders-prod"},
		{time: "10:00:02", title: "失败", status: statusFailed, detail: "permission denied", target: "orders-prod"},
		{time: "10:00:03", title: "成功", status: statusDone, rows: 3, target: "inventory-staging"},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	dc := testOffscreenSurface(t, d.layout.client.Right).dc
	return d, dc
}
