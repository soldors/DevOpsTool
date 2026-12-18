package httpsvc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"testing"
	"time"
)

func TestTimingV050StagesAndReuse(t *testing.T) {
	// Avoid measuring scheduler delays instead of the intended phases on busy CI.
	wrote := make(chan struct{}, 1)
	firstByte := make(chan struct{}, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest:         func(httptrace.WroteRequestInfo) { wrote <- struct{}{} },
		GotFirstResponseByte: func() { firstByte <- struct{}{} },
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-wrote:
		case <-r.Context().Done():
			return
		}
		time.Sleep(10 * time.Millisecond)
		w.Header().Set("X-Peer", r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-firstByte:
		case <-r.Context().Done():
			return
		}
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()
	_, s := fixture(t)
	var original string
	for n := 1; n <= 2; n++ {
		_, resp, err := s.Send(ctx, frozen("GET", srv.URL), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		const want = StageWriteBit | StageWaitBit | StageReadBit | StageFirstByteBit
		if resp.StagesCollected&want != want || resp.BodyPreview != "payload" {
			t.Fatalf("request %d: unexpected timing mask %#x or body %q", n, resp.StagesCollected, resp.BodyPreview)
		}
		if resp.StageWrite < 0 || resp.StageWait < 5*time.Millisecond || resp.StageRead < 5*time.Millisecond {
			t.Fatalf("request %d: write=%s wait=%s read=%s", n, resp.StageWrite, resp.StageWait, resp.StageRead)
		}
		if resp.StageWrite+resp.StageWait > resp.StageFirstByte || resp.StageFirstByte+resp.StageRead > resp.Elapsed {
			t.Fatalf("request %d: invalid cumulative timing: %+v", n, resp)
		}
		var peer string
		for _, h := range resp.Headers {
			if h.Key == "X-Peer" {
				peer = h.Value
			}
		}
		if peer == "" {
			t.Fatal("missing server connection identity")
		}
		reused := peer == original
		if resp.Reused != reused || (reused && resp.StagesCollected&StageConnectBit != 0) {
			t.Fatalf("request %d: expected reuse=%t, got reuse=%t mask=%#x", n, reused, resp.Reused, resp.StagesCollected)
		}
		original = peer
	}
}
