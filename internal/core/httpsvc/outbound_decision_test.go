package httpsvc

// G56 · 认证出站决策、字段校验与匿名兼容。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/credentials"
)

func TestNoValidCredentialsMeansZeroOutbound(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)

	cases := []struct {
		name    string
		style   apicfg.AuthStyle
		secrets core.Secrets
	}{
		{"Bearer 缺字段", apicfg.AuthBearer, core.Secrets{"apiKey": "x"}},
		{"Bearer 空字段", apicfg.AuthBearer, core.Secrets{"password": ""}},
		{"Basic 缺用户名", apicfg.AuthBasic, core.Secrets{"password": "pw"}},
		{"APIKey 空值", apicfg.AuthAPIKey, core.Secrets{"apiKey": "  "}},
		{"完全无凭据", apicfg.AuthBearer, core.Secrets{}},
	}
	for _, c := range cases {
		f := frozen("GET", srv.URL) // 回环豁免，排除 TLS 策略干扰
		f.AuthStyle = c.style
		before := hits.Load()
		_, _, err := s.Send(context.Background(), f, c.secrets, 0)
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("%s 应拒绝: %v", c.name, err)
		}
		if hits.Load() != before {
			t.Fatalf("%s 应零出站: %d → %d", c.name, before, hits.Load())
		}
	}
}

func TestAuthStylesWithTemporaryCredentials(t *testing.T) {
	var gotAuth, gotUser, gotPass, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("X-API-Key")
		gotUser, gotPass, _ = r.BasicAuth()
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, s := fixture(t)

	// Bearer（临时凭据）。
	f := frozen("GET", srv.URL)
	f.AuthStyle = apicfg.AuthBearer
	if _, _, err := s.Send(context.Background(), f, core.Secrets{"password": "tmp-bearer-11"}, 0); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tmp-bearer-11" {
		t.Fatalf("Bearer: %s", gotAuth)
	}
	// Basic。
	f2 := frozen("GET", srv.URL)
	f2.AuthStyle = apicfg.AuthBasic
	if _, _, err := s.Send(context.Background(), f2, core.Secrets{"username": "tmp-user", "password": "tmp-basic-22"}, 0); err != nil {
		t.Fatal(err)
	}
	if gotUser != "tmp-user" || gotPass != "tmp-basic-22" {
		t.Fatalf("Basic: %s:%s", gotUser, gotPass)
	}
	// API Key。
	f3 := frozen("GET", srv.URL)
	f3.AuthStyle = apicfg.AuthAPIKey
	if _, _, err := s.Send(context.Background(), f3, core.Secrets{"apiKey": "tmp-key-33"}, 0); err != nil {
		t.Fatal(err)
	}
	if gotKey != "tmp-key-33" {
		t.Fatalf("APIKey: %s", gotKey)
	}
}

func TestCredentialRefFieldValidationBeforeSend(t *testing.T) {
	// 调用方门禁：凭据存储按认证风格校验字段（元数据，不解密）。
	store, err := credentials.Open(t.TempDir()+"/credentials.json", fakeProtector56{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put("cred-partial", credentials.KindUserPass, map[string]string{"username": "u"}); err != nil {
		t.Fatal(err)
	}
	// Basic 需要 username+password：password 缺失 → invalid。
	err = store.ValidateRef("cred-partial", "basic")
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("字段校验应 invalid: %v", err)
	}
	// 校验失败发生在出站前：配合 Send 的零出站保证。
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()
	_, s := fixture(t)
	f := frozen("GET", srv.URL)
	f.AuthStyle = apicfg.AuthBasic
	if _, _, err := s.Send(context.Background(), f, core.Secrets{"username": "u"}, 0); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("Send 应拒绝: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("校验失败不得出站")
	}
}

type fakeProtector56 struct{}

func (fakeProtector56) Protect(plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}
func (fakeProtector56) Unprotect(blob []byte) ([]byte, error) {
	return append([]byte(nil), blob...), nil
}

func TestAnonymousLegacyCompatibility(t *testing.T) {
	// 匿名旧请求（无 AuthStyle/凭据引用）继续工作。
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	_, s := fixture(t)
	// 旧形态：无认证、无头、无正文。
	id, resp, err := s.Send(context.Background(), frozen("GET", srv.URL), nil, 0)
	if err != nil {
		t.Fatalf("匿名旧请求应兼容: %v", err)
	}
	if resp.StatusCode != 204 || hits.Load() != 1 {
		t.Fatalf("匿名请求异常: %d %d", resp.StatusCode, hits.Load())
	}
	_ = id
}
