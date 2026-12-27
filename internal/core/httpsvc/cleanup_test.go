package httpsvc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"opstool/internal/core"
	"testing"
	"time"
)

func TestServiceCloseCancelsStreamingResponse(t *testing.T) {
	started, disconnected := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		close(disconnected)
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()
	_, s := fixture(t)
	defer s.Close()
	done := make(chan error, 1)
	go func() {
		_, _, err := s.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(4 * time.Second):
		t.Fatal("no request")
	}
	go s.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("false success")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("request stuck")
	}
	select {
	case <-disconnected:
	case <-time.After(4 * time.Second):
		t.Fatal("socket still open")
	}
}
