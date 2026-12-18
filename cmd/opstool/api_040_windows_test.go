package main

import (
	"net/http"
	"net/http/httptest"
	"opstool/internal/core/apicfg"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAPI040LiveChain(t *testing.T) {
	d, b, _ := newLiveSendWindow(t)
	var calls atomic.Int32
	var reject atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			if reject.Load() {
				w.WriteHeader(401)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "cookie-445566", Path: "/"})
			w.Header().Set("X-Trace", "trace-value")
			w.Write([]byte("{\"data\":{\"token\":\"test-token-7700\"},\"ids\":[9007199254740993]}"))
		case "/orders/9007199254740993":
			calls.Add(1)
			cookie, e := r.Cookie("sid")
			if e != nil || cookie.Value != "cookie-445566" || r.Header.Get("Authorization") != "Bearer test-token-7700" || r.Header.Get("X-Trace") != "trace-value" {
				t.Error("bad cookie, token or header")
				w.WriteHeader(403)
				return
			}
			w.Write([]byte("test-token-7700 cookie-445566"))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	a := &d.app.api
	*a = apiState{liveMode: true, activeColl: -1, activeReq: -1, activeEnv: -1}
	plan := apicfg.ImportPlan{Name: "chain", Requests: []apicfg.Request{
		{Name: "A orders", URL: srv.URL + "/orders/{{id}}", Method: "GET", Headers: []apicfg.Header{{Key: "X-Trace", Value: "{{trace}}"}}, Flow: apiFlow{Bearer: "token"}},
		{Name: "Z login", URL: srv.URL + "/login", Method: "POST", Flow: apiFlow{Extract: "token=$.data.token;id=$.ids[0];trace=header:X-Trace"}},
	}}
	if err := d.applyAPIImport(plan); err != nil {
		t.Fatal(err)
	}
	run := func() {
		d.startAPIBatch(a.collections[0].id)
		for i := 0; i < 5; i++ {
			b.wg.Wait()
			d.drainPending()
			if !a.batch.active {
				break
			}
		}
		if a.batch.active || a.pending {
			t.Fatal("batch stalled")
		}
	}
	run()
	if calls.Load() != 1 || a.response == nil || a.response.code != 200 {
		t.Fatalf("chain failed calls=%d resp=%+v", calls.Load(), a.response)
	}
	if strings.Contains(a.response.body, "7700") || strings.Contains(a.response.body, "445566") {
		t.Error("secret echoed")
	}
	for _, h := range b.store.ListHistory() {
		if strings.Contains(h.URL, "9007199254740993") {
			t.Error("dynamic ID in history")
		}
	}
	if err := b.store.Reload(); err != nil {
		t.Fatal(err)
	}
	saved := b.store.ListRequests(a.collections[0].id)
	if len(saved) != 2 || saved[0].Flow.Bearer != "token" || saved[1].Flow.Extract == "" {
		t.Fatalf("rules lost after reload: %+v", saved)
	}
	reject.Store(true)
	run()
	if calls.Load() != 1 {
		t.Error("stale token used after failed login")
	}
}
func TestAPI040ScopeAndRules(t *testing.T) {
	a := apiState{}
	k := apiSessionKey{"qa", "ssh", "https://example.test"}
	s := a.sessionFor(k)
	s.vars["id"] = "A"
	for _, other := range []apiSessionKey{{"other", k.route, k.origin}, {k.env, "", k.origin}, {k.env, k.route, "https://example.test:123"}} {
		if len(a.sessionFor(other).vars) != 0 {
			t.Fatal("scope leak")
		}
	}
	for _, rule := range []string{"x=$.a;x=$.b", "x=", "1=foo", "x=$.a["} {
		if _, e := apiRules(rule); e == nil {
			t.Fatalf("invalid rule %s", rule)
		}
	}
}
func TestAPI040LiveFiles(t *testing.T) {
	d, b, _ := newLiveSendWindow(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1024); err != nil || r.FormValue("name") != "中文" || len(r.MultipartForm.File["doc"]) != 1 {
			t.Error("missing multipart")
			w.WriteHeader(400)
			return
		}
		w.Write([]byte{0, 1, 2, 255})
	}))
	defer srv.Close()
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "输入.txt"), filepath.Join(dir, "输出.bin")
	if err := os.WriteFile(src, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &d.app.api
	*a = apiState{liveMode: true, activeColl: -1, activeReq: -1, activeEnv: -1, method: "POST", url: srv.URL, body: "name=中文", bodyType: apiBodyMultipart, downloadNext: dst}
	a.fileScopes = map[string]apiSessionKey{"": {origin: srv.URL}}
	a.fileDrafts = map[string][]apiFile{a.activeRequestID(): {{Field: "doc", Path: src}}}
	d.sendAPI()
	b.wg.Wait()
	d.drainPending()
	data, e := os.ReadFile(dst)
	if e != nil || string(data) != string([]byte{0, 1, 2, 255}) || a.downloadNext != "" {
		t.Fatalf("download failed %v %+v", e, a.response)
	}
}

func TestAPI040DependencyErrors(t *testing.T) {
	d, _, _ := newLiveSendWindow(t)
	a := &d.app.api
	*a = apiState{activeColl: -1, activeReq: -1, activeEnv: -1}
	plan := apicfg.ImportPlan{Name: "cycles", Requests: []apicfg.Request{
		{Name: "a", URL: "https://example.test/{{b}}", Method: "GET", Flow: apiFlow{Extract: "a=$.a"}},
		{Name: "b", URL: "https://example.test/{{a}}", Method: "GET", Flow: apiFlow{Extract: "b=$.b"}},
	}}
	if e := d.applyAPIImport(plan); e != nil {
		t.Fatal(e)
	}
	c := a.collections[0]
	items := []apiBatchItem{{collID: c.id, reqID: c.reqs[0].id}, {collID: c.id, reqID: c.reqs[1].id}}
	if _, e := a.orderAPIFlow(items); e == nil || !strings.Contains(e.Error(), "循环") {
		t.Fatalf("cycle error %v", e)
	}
	a.flow.Extract = "b=$.id"
	if _, e := a.orderAPIFlow(items); e == nil || !strings.Contains(e.Error(), "重复") {
		t.Fatalf("duplicate error %v", e)
	}
}
