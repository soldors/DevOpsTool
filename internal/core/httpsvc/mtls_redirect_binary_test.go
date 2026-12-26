package httpsvc

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func testCertPEM(t *testing.T, cn string, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, isCA, server bool) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	if isCA {
		tmpl.KeyUsage |= x509.KeyUsageCertSign | x509.KeyUsageCRLSign
		tmpl.BasicConstraintsValid = true
		tmpl.IsCA = true
		parent, parentKey = tmpl, key
	}
	if server {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tmpl.DNSNames = []string{"localhost"}
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	} else if !isCA {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func TestMTLSClientCertificateHandshakeAndSharedTransportUntouched(t *testing.T) {
	caCertPEM, caKeyPEM := testCertPEM(t, "test-ca", nil, nil, true, false)
	caBlock, _ := pem.Decode(caCertPEM)
	caCert, err := x509.ParseCertificate(caBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	caKeyBlock, _ := pem.Decode(caKeyPEM)
	caKey, err := x509.ParseECPrivateKey(caKeyBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	serverCertPEM, serverKeyPEM := testCertPEM(t, "server", caCert, caKey, false, true)
	serverCert, err := tls.X509KeyPair(serverCertPEM, serverKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	clientCertPEM, clientKeyPEM := testCertPEM(t, "client", caCert, caKey, false, false)
	clientCA := x509.NewCertPool()
	clientCA.AppendCertsFromPEM(caCertPEM)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "missing client cert", 400)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte("mtls-ok"))
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{serverCert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clientCA}
	srv.StartTLS()
	defer srv.Close()

	rootPool := x509.NewCertPool()
	rootPool.AppendCertsFromPEM(caCertPEM)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: rootPool}}
	events := core.NewDispatcher()
	svc := NewService(events)
	defer svc.Close()
	svc.SetTransportForTest(tr)

	// Without a client cert the mTLS server must reject the handshake (zero response).
	if _, resp, err := svc.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0); err == nil {
		t.Fatalf("mTLS handshake unexpectedly succeeded: %+v", resp)
	}

	dir := t.TempDir()
	certPath := filepath.Join(dir, "client.crt")
	keyPath := filepath.Join(dir, "client.key")
	if err := os.WriteFile(certPath, clientCertPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, clientKeyPEM, 0600); err != nil {
		t.Fatal(err)
	}
	sharedBefore := len(tr.TLSClientConfig.Certificates)
	f := frozen("GET", srv.URL)
	f.ClientCertPath, f.ClientKeyPath = certPath, keyPath
	_, resp, err := svc.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil {
		t.Fatalf("configured mTLS send failed: %v", err)
	}
	if resp.StatusCode != 200 || resp.BodyPreview != "mtls-ok" {
		t.Fatalf("mTLS response: %+v", resp)
	}
	if len(tr.TLSClientConfig.Certificates) != sharedBefore {
		t.Fatal("mTLS mutated shared Transport TLSClientConfig certificates")
	}
	if len(svc.client.Transport.(*http.Transport).TLSClientConfig.Certificates) != sharedBefore {
		t.Fatal("mTLS mutated shared service transport")
	}
	// Encrypted legacy PEM private key with passphrase via secrets.
	encBlock, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", clientKeyPEMBlockBytes(t, clientKeyPEM), []byte("key-pass-1"), x509.PEMCipherAES256)
	if err != nil {
		t.Fatal(err)
	}
	encKeyPath := filepath.Join(dir, "client-enc.key")
	if err := os.WriteFile(encKeyPath, pem.EncodeToMemory(encBlock), 0600); err != nil {
		t.Fatal(err)
	}
	f2 := f
	f2.ClientKeyPath = encKeyPath
	if _, _, err := svc.Send(context.Background(), f2, core.Secrets{}, 0); err == nil {
		t.Fatal("encrypted key without passphrase unexpectedly succeeded")
	}
	if _, resp2, err := svc.Send(context.Background(), f2, core.Secrets{"clientKeyPassphrase": "key-pass-1"}, 0); err != nil || resp2.StatusCode != 200 {
		t.Fatalf("encrypted key with passphrase failed: %v", err)
	}
}

func clientKeyPEMBlockBytes(t *testing.T, p []byte) []byte {
	t.Helper()
	b, _ := pem.Decode(p)
	if b == nil {
		t.Fatal("bad client key PEM")
	}
	return b.Bytes
}

func TestNoFollowRedirectsStopsAt3xx(t *testing.T) {
	srvA, _, hitsB := dualOriginFixture(t, 302)
	_, svc := fixture(t)
	_, resp, err := svc.Send(context.Background(), frozen("GET", srvA.URL+"/start"), core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("default anonymous redirect should follow: %v %d", err, resp.StatusCode)
	}
	first := hitsB.Load()
	f := frozen("GET", srvA.URL+"/start")
	f.NoFollowRedirects = true
	_, resp, err = svc.Send(context.Background(), f, core.Secrets{}, 0)
	if err != nil || resp.StatusCode != 302 {
		t.Fatalf("NoFollowRedirects should return 302: %v %d", err, resp.StatusCode)
	}
	location := ""
	for _, h := range resp.Headers {
		if strings.EqualFold(h.Key, "Location") {
			location = h.Value
		}
	}
	if !strings.Contains(location, "/final") {
		t.Fatalf("missing Location header: %q", location)
	}
	if hitsB.Load() != first {
		t.Fatal("NoFollowRedirects still followed")
	}
}

func TestDetectBinaryResponsePDFPNGNUL(t *testing.T) {
	if ok, mime, name := detectBinaryResponse("application/pdf; charset=binary", `attachment; filename="../evil.pdf"`, []byte("%PDF-1.7")); !ok || mime != "application/pdf" || name != "evil.pdf" {
		t.Fatalf("pdf detect = %v %q %q", ok, mime, name)
	}
	if ok, mime, _ := detectBinaryResponse("image/png", "", []byte("\x89PNG\r\n\x1a\n")); !ok || mime != "image/png" {
		t.Fatalf("png detect = %v %q", ok, mime)
	}
	if ok, _, _ := detectBinaryResponse("text/plain", "", []byte("abc\x00def")); !ok {
		t.Fatal("NUL payload should be binary")
	}
	if ok, _, _ := detectBinaryResponse("application/json", "", []byte(`{"ok":true}`)); ok {
		t.Fatal("JSON marked binary")
	}
	raw := []byte("%PDF-1.7\x00binary-secret")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="../evil.pdf"`)
		_, _ = w.Write(raw)
	}))
	defer srv.Close()
	_, svc := fixture(t)
	_, resp, err := svc.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.IsBinary || resp.ContentType != "application/pdf" || resp.SuggestedFilename != "evil.pdf" {
		t.Fatalf("binary response metadata: %+v", resp)
	}
	if strings.Contains(resp.BodyPreview, "binary-secret") || !strings.Contains(resp.BodyPreview, "二进制响应") {
		t.Fatalf("bad binary preview: %q", resp.BodyPreview)
	}
	if len(resp.BodyRaw) != len(raw) {
		t.Fatalf("BodyRaw len=%d want %d", len(resp.BodyRaw), len(raw))
	}
}
