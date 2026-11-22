package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
)

func TestCodexPreflightProtectedAPIMustWaitForCredentials(t *testing.T) {
	var received atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		received.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()

	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{api: bridge}}
	d.app.api.liveMode = true
	d.app.api.url = server.URL
	d.app.api.authStyle = "basic"
	d.sendAPI()
	bridge.wg.Wait()
	if got := received.Load(); got != 0 {
		t.Fatalf("protected request without configured credentials reached the test server (%d)", got)
	}
}
