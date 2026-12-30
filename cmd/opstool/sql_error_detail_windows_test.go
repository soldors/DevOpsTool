package main

import (
	"opstool/internal/core"
	coreexec "opstool/internal/core/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestOnLiveEventPreservesServerErrorDetailOverGenericDiagnostic(t *testing.T) {
	const detail = "SQL Server 错误 207（第 1 行）：列名 'invalid' 无效。"
	diag := &coreexec.Diagnostic{ErrorKind: core.ErrInvalid, Message: "执行请求或 SQL 无效（SQL Server 错误 207，第 1 行）"}
	for _, tc := range []struct {
		err  *core.Error
		want string
	}{
		{core.NewError(core.ErrInvalid, "mssql.run", detail+" password='never show' token=private123", nil), detail},
		{nil, diag.Message},
		{core.NewError(core.ErrInvalid, "mssql.run", " ", nil), diag.Message},
		{core.NewError(core.ErrPermission, "mssql.run", "private123", core.ErrReadOnlyProtection), "应用只读保护已拦截本次操作"},
	} {
		d, s := d2Window()
		s.runSQL, s.runID, s.status = "select invalid", "run-207", statusRunning
		d.app.runningSession = s.id
		d.onLiveEvent(core.Event{Kind: core.EventRun, SessionID: core.SessionID(strconv.Itoa(s.id)), ID: s.runID, State: string(core.RunFailed), Err: tc.err, Payload: diag})
		msg := resultMessage(s)
		if !strings.Contains(msg, tc.want) || strings.Contains(msg, "mssql.run:") || strings.Contains(msg, "never show") || strings.Contains(msg, "private123") || strings.Count(msg, "207") > 1 {
			t.Fatal(msg)
		}
		if h := s.explorer.hist; len(h) == 0 || h[len(h)-1].errorMsg != msg {
			t.Fatal("history does not match result message")
		}
	}
}

func TestOnLiveEventPreservesServerErrorPaging(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := d2Window()
	d.dpi = 96
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	surface, _, ok := newIconBitmap(0, 400)
	if !ok {
		t.Fatal("bitmap")
	}
	defer surface.release()
	s.status = statusFailed
	s.result.status = statusFailed
	s.result.message = strings.Repeat("长标识符", 50) + "\r\n列名 'bad' 无效。"
	for _, messages := range []bool{true, false} {
		s.result.errorPage = 0
		for i := 0; i < 40; i++ {
			d.hits.reset()
			if messages {
				d.paintMessages(surface.dc, box(0, 0, 360, 84), s)
			} else {
				d.paintGrid(surface.dc, box(0, 0, 360, 84), s)
			}
			if len(d.hits.regions) == 0 {
				t.Fatal("missing page control")
			}
			d.dispatch(d.hits.regions[0].action)
			if s.result.errorPage == 0 && i > 0 {
				break
			}
			if s.result.errorPage != i+1 || i == 39 {
				t.Fatalf("page %d", s.result.errorPage)
			}
		}
	}
}
