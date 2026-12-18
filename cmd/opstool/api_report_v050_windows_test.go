package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"opstool/internal/core/apicfg"
)

func TestAPI050BatchReportFailureSkipAndExport(t *testing.T) {
	d, bridge, _ := newLiveSendWindow(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"token":"rejected-token-050","message":"private-login-detail"}`))
		case "/health":
			w.Write([]byte("private-health-detail"))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	a := &d.app.api
	*a = apiState{liveMode: true, activeColl: -1, activeReq: -1, activeEnv: -1}
	plan := apicfg.ImportPlan{Name: "report", Requests: []apicfg.Request{
		{Name: "A login", Method: "POST", URL: srv.URL + "/login", Flow: apiFlow{Extract: "token=$.token"}},
		{Name: "B orders", Method: "GET", URL: srv.URL + "/orders", Flow: apiFlow{Bearer: "token"}},
		{Name: "C health", Method: "GET", URL: srv.URL + "/health"},
	}}
	if err := d.applyAPIImport(plan); err != nil {
		t.Fatal(err)
	}
	d.startAPIBatch(a.collections[0].id)
	for i := 0; i < 5 && a.batch.active; i++ {
		bridge.wg.Wait()
		d.drainPending()
	}
	if a.pending || a.batch.active {
		t.Fatal("batch stalled")
	}
	rows := a.lastReport.rows
	if len(rows) != 3 {
		t.Fatalf("got %d report rows, want 3", len(rows))
	}
	data := string(a.lastReport.csv())
	for i, want := range []struct {
		status string
		code   int
	}{{"失败", 401}, {"跳过", 0}, {"成功", 200}} {
		row := rows[i]
		name := plan.Requests[i].Name
		if row.name != name || row.status != want.status || row.code != want.code {
			t.Errorf("row %d: got %q %q %d, want %q %q %d", i, row.name, row.status, row.code, name, want.status, want.code)
		}
		if !strings.Contains(data, name) || !strings.Contains(data, want.status) {
			t.Errorf("CSV missing name or status for row %d", i)
		}
	}
	for _, s := range []string{srv.URL, "rejected-token-050", "private-login-detail", "private-health-detail"} {
		if strings.Contains(data, s) {
			t.Error("report exposed URL or private response content")
		}
	}
	rows[0].name = "=1+2"
	if !strings.Contains(string(a.lastReport.csv()), "'=1+2") {
		t.Error("CSV request name missing spreadsheet formula protection")
	}
}
