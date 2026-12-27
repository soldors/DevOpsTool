package httpsvc

// Opt-in real-dependency smoke tests. Every test below is skipped unless
// OPSTOOL_HTTPSVC_LIVE=1 and the per-case URL/variable is explicitly set.
// The default offline go test run never touches the network.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"strings"
	"testing"

	"opstool/internal/core"
)

func smokeHTTPSVCGate(t *testing.T) {
	t.Helper()
	if os.Getenv("OPSTOOL_HTTPSVC_LIVE") != "1" {
		t.Skip("set OPSTOOL_HTTPSVC_LIVE=1 and the per-case OPSTOOL_HTTPSVC_* variables for real HTTP smoke")
	}
}

func TestSmokeHTTPSVCProxy(t *testing.T) {
	smokeHTTPSVCGate(t)
	proxyURL := strings.TrimSpace(os.Getenv("OPSTOOL_HTTPSVC_PROXY_URL"))
	if proxyURL == "" {
		t.Skip("set OPSTOOL_HTTPSVC_PROXY_URL (for example http://127.0.0.1:3128) to run the proxy smoke")
	}
	cases := []struct{ name, env string }{
		{"http", "OPSTOOL_HTTPSVC_PROXY_HTTP_URL"},
		{"https", "OPSTOOL_HTTPSVC_PROXY_HTTPS_URL"},
	}
	ran := false
	for _, tc := range cases {
		target := strings.TrimSpace(os.Getenv(tc.env))
		if target == "" {
			continue
		}
		ran = true
		t.Run(tc.name, func(t *testing.T) {
			_, svc := fixture(t)
			f := frozen("GET", target)
			f.ProxyURL = proxyURL
			if os.Getenv("OPSTOOL_HTTPSVC_PROXY_INSECURE_TLS") == "1" {
				f.InsecureTLS = true
			}
			_, resp, err := svc.Send(context.Background(), f, core.Secrets{}, 0)
			if err != nil {
				t.Fatalf("proxy %s smoke failed: %v", tc.name, err)
			}
			if resp == nil || resp.StatusCode < 200 || resp.StatusCode >= 400 {
				t.Fatalf("proxy %s smoke response: %+v", tc.name, resp)
			}
			if want := os.Getenv("OPSTOOL_HTTPSVC_PROXY_EXPECT"); want != "" && !strings.Contains(resp.BodyPreview, want) {
				t.Fatalf("proxy %s body missing %q: %q", tc.name, want, resp.BodyPreview)
			}
			t.Logf("HTTPSVC proxy smoke %s: status=%d bytes=%d", tc.name, resp.StatusCode, resp.BodyBytes)
		})
	}
	if !ran {
		t.Skip("set OPSTOOL_HTTPSVC_PROXY_HTTP_URL and/or OPSTOOL_HTTPSVC_PROXY_HTTPS_URL")
	}
}

func TestSmokeHTTPSVCGBK(t *testing.T) {
	smokeHTTPSVCGate(t)
	url := strings.TrimSpace(os.Getenv("OPSTOOL_HTTPSVC_GBK_URL"))
	if url == "" {
		t.Skip("set OPSTOOL_HTTPSVC_GBK_URL to a GBK/GB18030 response endpoint to run the charset smoke")
	}
	_, svc := fixture(t)
	_, resp, err := svc.Send(context.Background(), frozen("GET", url), core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("GBK smoke: %v", err)
	}
	if resp.BodyCharset != "GB18030" {
		t.Fatalf("GBK smoke BodyCharset=%q want GB18030", resp.BodyCharset)
	}
	if want := os.Getenv("OPSTOOL_HTTPSVC_GBK_EXPECT"); want != "" && !strings.Contains(resp.BodyPreview, want) {
		t.Fatalf("GBK smoke preview missing %q: %q", want, resp.BodyPreview)
	}
	t.Logf("HTTPSVC GBK smoke charset=%s preview=%q", resp.BodyCharset, resp.BodyPreview)
}

func TestSmokeHTTPSVCMTLS(t *testing.T) {
	smokeHTTPSVCGate(t)
	url := strings.TrimSpace(os.Getenv("OPSTOOL_HTTPSVC_MTLS_URL"))
	certPath := strings.TrimSpace(os.Getenv("OPSTOOL_HTTPSVC_MTLS_CERT_FILE"))
	keyPath := strings.TrimSpace(os.Getenv("OPSTOOL_HTTPSVC_MTLS_KEY_FILE"))
	if url == "" || certPath == "" || keyPath == "" {
		t.Skip("set OPSTOOL_HTTPSVC_MTLS_URL/CERT_FILE/KEY_FILE to run the mTLS smoke")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if caPath := strings.TrimSpace(os.Getenv("OPSTOOL_HTTPSVC_MTLS_CA_FILE")); caPath != "" {
		pemBytes, err := os.ReadFile(caPath)
		if err != nil {
			t.Fatalf("read mTLS CA: %v", err)
		}
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			t.Fatal("mTLS CA file has no usable PEM certificate")
		}
		tr.TLSClientConfig.RootCAs = pool
	}
	_, svc := fixture(t)
	svc.SetTransportForTest(tr)
	f := frozen("GET", url)
	f.ClientCertPath, f.ClientKeyPath = certPath, keyPath
	if os.Getenv("OPSTOOL_HTTPSVC_MTLS_INSECURE_TLS") == "1" {
		f.InsecureTLS = true
	}
	_, resp, err := svc.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("mTLS smoke: %v", err)
	}
	if resp == nil || resp.StatusCode < 200 || resp.StatusCode >= 400 || !resp.TLSUsed {
		t.Fatalf("mTLS smoke response: %+v", resp)
	}
	t.Logf("HTTPSVC mTLS smoke: status=%d tls=%s", resp.StatusCode, resp.RemoteTLS)
}
