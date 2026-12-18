package httpsvc

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

type fakeHTTPTunnel struct {
	hostID  string
	addr    string
	backend string
}

func (f *fakeHTTPTunnel) DialContext(_ context.Context, hostID string) (func(context.Context, string, string) (net.Conn, error), error) {
	f.hostID = hostID
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		f.addr = addr
		return (&net.Dialer{}).DialContext(ctx, network, f.backend)
	}, nil
}

func tunnelURL(t *testing.T, serverURL, host string) string {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(u.Host)
	return "http://" + net.JoinHostPort(host, port) + "/"
}

func TestTunnelRequestUsesInjectedDialer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = io.WriteString(w, "via-tunnel")
	}))
	defer srv.Close()
	_, s := fixture(t)
	fake := &fakeHTTPTunnel{backend: strings.TrimPrefix(srv.URL, "http://")}
	s.SetSSHTunnelDialer(fake)
	f := frozen("GET", tunnelURL(t, srv.URL, "api.internal.test"))
	f.SSHHostID = "ssh-1"
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.BodyPreview != "via-tunnel" {
		t.Fatalf("status=%d body=%q", resp.StatusCode, resp.BodyPreview)
	}
	if fake.hostID != "ssh-1" || !strings.HasPrefix(fake.addr, "api.internal.test:") {
		t.Fatalf("hostID=%q addr=%q", fake.hostID, fake.addr)
	}
}

func TestTunnelRequestStillVerifiesTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)
	fake := &fakeHTTPTunnel{backend: strings.TrimPrefix(srv.URL, "https://")}
	s.SetSSHTunnelDialer(fake)
	u := tunnelURL(t, srv.URL, "api.internal.test")
	f := frozen("GET", strings.Replace(u, "http://", "https://", 1))
	f.SSHHostID = "ssh-1"
	_, _, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err == nil {
		t.Fatal("expected certificate verification failure through tunnel")
	}
	if !core.IsKind(err, core.ErrTLS) {
		t.Fatalf("error kind=%v err=%v", errors.Unwrap(err), err)
	}
}

func TestTunnelRequestKeepsRedirectPolicy(t *testing.T) {
	var hitsB atomic.Int32
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		w.WriteHeader(200)
	}))
	defer srvB.Close()
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", srvB.URL+"/final")
		w.WriteHeader(302)
	}))
	defer srvA.Close()
	_, s := fixture(t)
	fake := &fakeHTTPTunnel{backend: strings.TrimPrefix(srvA.URL, "http://")}
	s.SetSSHTunnelDialer(fake)
	f := frozen("GET", tunnelURL(t, srvA.URL, "api.internal.test")+"start?token=resolved")
	f.SSHHostID = "ssh-1"
	_, resp, err := s.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 302 || hitsB.Load() != 0 {
		t.Fatalf("status=%d hitsB=%d", resp.StatusCode, hitsB.Load())
	}
}

func TestTunnelRequestWithoutDialerFailsBeforeOutbound(t *testing.T) {
	_, s := fixture(t)
	f := frozen("GET", "http://untouched.invalid/")
	f.SSHHostID = "ssh-1"
	if _, _, err := s.Send(context.Background(), f, core.Secrets{}, 0); err == nil {
		t.Fatal("expected missing tunnel dialer error")
	}
	_ = apicfg.FrozenRequest{}
}
