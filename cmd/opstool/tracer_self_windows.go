package main

import (
	"os"
	"regexp"
	"strings"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/ocihook"
	"opstool/internal/core"
)

// The SQL workspace publishes its own completed runs on the UI thread.
// No external process, server polling connection or worker is involved.
func (d *nativeWindow) requestLocalOracle() {
	if !d.app.settings.LocalOracle.allows(oracleSelfName) {
		return
	}
	st := &d.app.tracer
	for i, s := range st.sessions {
		if s.mode == tracer.ModeLocalOracle && s.status != tracerReplay {
			d.tracerActivateSession(i)
			st.oci.selected = ociClient{}
			d.invalidate()
			return
		}
	}
	d.showConfirmWith("追踪 OpsTool 自身的 Oracle SQL", "仅记录本程序 SQL 工作区接下来提交的 Oracle 请求。SQL 原文可能含敏感数据，保存快照或导出前请核对。不会采集其他进程。", "开始追踪", d.openLocalOracle)
}

func (d *nativeWindow) openLocalOracle() {
	if !d.app.settings.LocalOracle.allows(oracleSelfName) {
		return
	}
	st := &d.app.tracer
	st.enabled = true
	st.oci.selected = ociClient{}
	s := &tracerSession{id: st.nextID, engine: tracer.EngineOracle, mode: tracer.ModeLocalOracle, connName: "OpsTool · Oracle", ring: tracer.NewRing(1024)}
	st.nextID++
	st.sessions = append(st.sessions, s)
	d.tracerActivateSession(len(st.sessions) - 1)
	st.machine = currentOracleMachine()
	st.filter = tracer.FilterSpec{}
	st.selected, st.detailTab, st.scroll = 0, 0, 0
	st.view.selectedID = ""
	st.follow = true
	d.startLocalOracle(s)
}

func (d *nativeWindow) startLocalOracle(s *tracerSession) {
	s.started = time.Now()
	s.lastTick, s.lastLen = time.Time{}, s.ring.Total()
	s.paused.Store(false)
	s.status = tracerRecording
	s.pendingSQL = make(map[string]string)
	d.invalidate()
}

var localORA = regexp.MustCompile("ORA-[0-9]{5}")
var localSensitive = ocihook.LocalSensitive

func (st *tracerState) beginLocalSQL(id string, target core.Target, sql string) {
	if target.Driver != core.DriverOracle || id == "" || sql == "" {
		return
	}
	for _, s := range st.sessions {
		if s.mode != tracer.ModeLocalOracle || s.status != tracerRecording || s.pendingSQL == nil {
			continue
		}
		switch {
		case len(sql) > 32<<10:
			sql = "[SQL 超过 32 KiB，已省略]"
		case localSensitive.MatchString(sql):
			sql = "[可能包含凭据，已省略 SQL]"
		}
		s.pendingSQL[id] = strings.Clone(sql)
	}
}

func (st *tracerState) finishLocalSQL(ev core.Event, e runEvent) {
	for _, s := range st.sessions {
		sql, ok := s.pendingSQL[ev.ID]
		if !ok {
			continue
		}
		delete(s.pendingSQL, ev.ID)
		if s.status != tracerRecording || ev.Target == nil || ev.Target.Driver != core.DriverOracle {
			return
		}
		raw := map[string]string{"result": e.status.label()}
		t := tracer.TraceEvent{ID: ev.ID, At: ev.StartedAt, Engine: tracer.EngineOracle, Kind: tracer.KindSQL,
			OracleSample: "OpsTool 本机", ClientPID: os.Getpid(), AppName: "OpsTool", ClientHost: st.machine.host, Database: ev.Target.Database, Schema: ev.Target.Schema,
			Executions: 1, SQL: sql, Raw: raw}
		switch strings.ToUpper(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sql), ";"))) {
		case "COMMIT", "COMMIT WORK":
			t.Kind = "COMMIT"
		case "ROLLBACK", "ROLLBACK WORK":
			t.Kind = "ROLLBACK"
		}
		if !ev.StartedAt.IsZero() && ev.At.After(ev.StartedAt) {
			t.DurationMS = float64(ev.At.Sub(ev.StartedAt)) / 1e6
		}
		if e.result != nil {
			t.RowCount = int64(e.result.eivedRows)
			if e.result.elapsed > 0 {
				t.DurationMS = float64(e.result.elapsed) / 1e6
			}
		}
		if e.status != statusDone {
			t.Error = true
			t.Kind = tracer.KindError
			raw["message"] = firstNonEmpty(localORA.FindString(e.message), raw["result"])
		}
		t.Fingerprint = tracer.Fingerprint(t)
		s.ring.Append(t)
	}
}
