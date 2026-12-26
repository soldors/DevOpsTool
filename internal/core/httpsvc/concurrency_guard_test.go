package httpsvc

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestConcurrentRedirectGuardMatrix(t *testing.T) {
	srvA, _, hitsB := dualOriginFixture(t, 302)
	_, s := fixture(t)
	const routines, loops = 12, 8
	var wg sync.WaitGroup
	errs := make(chan error, routines*loops)
	for i := 0; i < routines; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < loops; j++ {
				f := frozen("GET", srvA.URL+"/anon")
				want := 200
				switch i % 3 {
				case 1:
					f.URL = srvA.URL + "/blocked?token=resolved"
					want = 302
				case 2:
					f.NoFollowRedirects = true
					want = 302
				}
				_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
				if err != nil {
					errs <- fmt.Errorf("routine %d loop %d: %w", i, j, err)
					continue
				}
				if resp.StatusCode != want {
					errs <- fmt.Errorf("routine %d loop %d status=%d want %d", i, j, resp.StatusCode, want)
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	wantHits := int32((routines + 2) / 3 * loops) // i%3==0
	if got := hitsB.Load(); got != wantHits {
		t.Fatalf("cross-origin redirect hits=%d want %d", got, wantHits)
	}
}

func TestConcurrentRequestClientGuardIsolation(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events)
	defer s.Close()
	sentinel := &http.Transport{DisableKeepAlives: true}
	s.SetTransportForTest(sentinel)
	const routines, loops = 16, 24
	var wg sync.WaitGroup
	errs := make(chan error, routines*loops)
	for i := 0; i < routines; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < loops; j++ {
				f := frozen("GET", "http://127.0.0.1:1/")
				custom := false
				switch i % 3 {
				case 1:
					f.InsecureTLS = true
					custom = true
				case 2:
					f.ProxyURL = "http://127.0.0.1:9"
					custom = true
				}
				c, err := s.requestClient(context.Background(), f, core.Secrets{})
				if err != nil || c == nil {
					errs <- fmt.Errorf("requestClient: %v", err)
					continue
				}
				if custom == (c == s.client) {
					errs <- fmt.Errorf("client isolation broken custom=%v shared=%v", custom, c == s.client)
				}
				if custom && c.Transport == s.client.Transport {
					errs <- fmt.Errorf("per-request transport shares base")
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if s.client.Transport != sentinel {
		t.Fatal("concurrent requestClient mutated shared transport")
	}
}

func TestConcurrentCancelStormSingleTerminal(t *testing.T) {
	srv := hangServer(t)
	defer srv.Close()
	events, s := fixture(t)
	var mu sync.Mutex
	states := map[string][]string{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		defer mu.Unlock()
		switch ev.State {
		case "sending", "succeeded", "failed", "canceled":
			states[ev.ID] = append(states[ev.ID], ev.State)
		}
		if ev.State == "sending" {
			go s.Cancel(ev.ID)
		}
	})
	const n = 24
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = s.Send(context.Background(), frozen("GET", srv.URL+"/c"), core.Secrets{}, 0)
		}()
	}
	wg.Wait()
	s.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(states) != n {
		t.Fatalf("state groups=%d want %d", len(states), n)
	}
	for id, list := range states {
		terms := 0
		for _, st := range list {
			if st == "succeeded" || st == "failed" || st == "canceled" {
				terms++
			}
		}
		if terms != 1 {
			t.Fatalf("id %s terminal count=%d states=%v", id, terms, list)
		}
	}
}

func BenchmarkRedirectPolicyAllowed(b *testing.B) {
	u, _ := http.NewRequest("GET", "https://example.test/start", nil)
	g := &outboundGuard{originalURL: u.URL}
	req := u.WithContext(context.WithValue(u.Context(), redirectGuardKey{}, g))
	via := []*http.Request{req}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := redirectPolicy(req, via); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildOutboundGuard(b *testing.B) {
	f := apicfg.FrozenRequest{Method: apicfg.MethodGet, URL: "https://example.test/a?x=1", Body: "{}"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if g := buildOutboundGuard(f); g == nil || !g.hasBody || !g.hasQuery {
			b.Fatal("guard")
		}
	}
}
