package httpsvc

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestProtectedVariableRequiresHTTPSWithoutAuthStyle(t *testing.T) {
	env := &apicfg.Environment{Variables: []apicfg.Variable{{Key: "token", Secret: true, CredentialRef: "token-ref"}}}
	req := apicfg.Request{Method: apicfg.MethodGet, URL: "http://api.example.test/items/{{ token }}"}
	vals := map[string]string{"token": "protected-value"}
	f, err := apicfg.FreezeRequestSecrets(req, env, vals)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.SecretSources) != 1 || !buildOutboundGuard(f).hasAuth || validateOutboundAuth(f, nil) == nil {
		t.Fatal("protected variable must activate transport and redirect policies")
	}
	req.URL = "https://{{ token }}.example.test/items"
	if _, err := apicfg.FreezeRequestSecrets(req, env, vals); err == nil {
		t.Fatal("protected variable accepted in destination hostname")
	}
}

func TestBasicAuthEncodedValueIsRedacted(t *testing.T) {
	f := apicfg.FrozenRequest{AuthStyle: apicfg.AuthBasic}
	secrets := core.Secrets{"username": "username", "password": "password"}
	if !containsSecretValue("Basic dXNlcm5hbWU6cGFzc3dvcmQ=", outboundSecrets(f, secrets)) {
		t.Fatal("encoded authentication value omitted from response redaction")
	}
}
