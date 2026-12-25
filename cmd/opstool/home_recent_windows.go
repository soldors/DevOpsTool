package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func homeRecentRows(items []homeItem, filter int) []homeItem {
	var rows []homeItem
	for _, item := range items {
		if filter != 0 && int(item.kind)+1 != filter {
			continue
		}
		rows = append(rows, item)
		if len(rows) == 30 {
			break
		}
	}
	return rows
}

// SaveSnapshot encodes the local save time in the filename. Never decode
// event payloads just to populate the dashboard.
func (d *nativeWindow) homeTraces() []homeItem {
	var rows []homeItem
	for _, s := range d.app.tracer.sessions {
		if !s.started.IsZero() && s.status != tracerReplay {
			rows = append(rows, homeItem{
				name:    firstNonEmpty(s.connName, "追踪会话"),
				detail:  s.engine.Label() + " · 会话",
				kind:    moduleTrace,
				traceID: s.id,
				at:      s.started,
			})
		}
	}
	dir := d.tracerSnapshotDirOrDefault()
	entries, _ := os.ReadDir(dir)
	const stamp = "20060102-150405"
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), ".json")
		i := len(base) - len(stamp) - 1
		if i <= 0 || base[i] != '-' {
			continue
		}
		at, err := time.ParseInLocation(stamp, base[i+1:], time.Local)
		if err == nil {
			rows = append(rows, homeItem{
				name:   "快照 · " + base[:i],
				detail: "追踪快照",
				id:     filepath.Join(dir, e.Name()),
				kind:   moduleTrace,
				at:     at,
			})
		}
	}
	return rows
}
