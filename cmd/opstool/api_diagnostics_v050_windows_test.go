package main

import (
	"encoding/csv"
	"opstool/internal/adapters/tracer"
	"opstool/internal/core/httpsvc"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAPI050TraceWindowAndSSH(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	s := d.tracerSessionForTest(tracer.EngineMSSQL, nil)
	start := time.Now()
	win := apiTimeWindow{start, start.Add(time.Millisecond * 50)}
	s.ring.Append(tracer.TraceEvent{ID: "outside", At: start.Add(-2 * time.Second)}, tracer.TraceEvent{ID: "hit", At: start}, tracer.TraceEvent{ID: "past", At: start.Add(time.Second * 2)})
	d.app.api.diagWindow = win
	d.apiDiagnosticAction("api-sql-window", "trace:"+itoa(s.id))
	if rows := d.tracerVisibleEvents(); len(rows) != 1 || rows[0].ID != "hit" {
		t.Fatalf("time filter %v", rows)
	}
	d.tracerDispatch(act("tracer-api-clear", "", 0))
	if len(d.tracerVisibleEvents()) != 3 {
		t.Fatal("filter lost original events")
	}
	d.app.api.response = &apiResponse{window: win, route: "jump", host: "api.test"}
	d.app.ssh.hosts = []sshHost{{id: "extra", host: "other"}, {id: "web", host: "API.TEST"}, {id: "jump", host: "jump.test"}}
	items := d.apiDiagnosticItems("api-ssh-link")
	if len(items) != 3 || items[0].value != "ssh:jump" || items[1].value != "ssh:web" {
		t.Fatalf("ssh order %v", items)
	}
}
func TestAPI050ReportCancel(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	b := &d.app.api.batch
	*b = apiBatchState{active: true, cancel: true, order: []apiBatchItem{{name: "one"}, {name: "two"}, {name: "three"}}}
	b.record("成功", "", &apiResponse{code: 200, elapsed: 25 * time.Millisecond})
	b.cursor++
	d.finishAPIBatch("已取消")
	r := d.app.api.lastReport
	if len(r.rows) != 3 || r.rows[1].status != "取消" || r.rows[2].status != "未执行" || !strings.Contains(r.summary(), "25.0 ms") {
		t.Fatal(r)
	}
}
func TestAPI050DetailTiming(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	r := &apiResponse{code: 200, elapsed: time.Second}
	r.measure(&httpsvc.Response{CompletedAt: time.Now(), Elapsed: time.Second, Reused: true, Hops: 1, StagesCollected: httpsvc.StageReadBit | httpsvc.StageWaitBit | httpsvc.StageFirstByteBit, StageRead: time.Millisecond * 50, StageWait: time.Millisecond * 900, StageFirstByte: time.Millisecond * 950})
	if len(r.timing) != 3 || !r.window.valid() || !r.reused {
		t.Fatal(r)
	}
	d.app.api.response = r
	d.paintAPIDetails(0, d.apiDetailsRect(v5WorkArea(1000, 720)))
}

func TestAPI050CSVNoReplace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "report.csv")
	r := apiRunReport{rows: []apiRunRow{{name: "  +test", timing: []apiTiming{{"等待", time.Millisecond * 3}}}}}
	if e := apiPublishText(p, string(r.csv()), false); e != nil {
		t.Fatal(e)
	}
	if e := apiPublishText(p, "wrong", false); e == nil {
		t.Fatal("overwritten")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	lines, e := csv.NewReader(strings.NewReader(string(b))).ReadAll()
	if e != nil || len(lines) != 2 || lines[1][3] != "'  +test" || lines[1][16] != "3.000" {
		t.Fatal(lines, e)
	}
}
