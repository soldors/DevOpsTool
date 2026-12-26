package apicfg

import (
	"encoding/json"
	"testing"
)

func TestHeaderDisabledRoundTripAndFreezeSkip(t *testing.T) {
	// JSON persistence round-trip: old JSON defaults to false, true survives.
	b, err := json.Marshal(Header{Key: "X-Disabled", Value: "v", Disabled: true})
	if err != nil {
		t.Fatal(err)
	}
	var got Header
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Disabled || got.Key != "X-Disabled" {
		t.Fatalf("disabled header round-trip lost: %+v (json=%s)", got, b)
	}
	var legacy Header
	if err := json.Unmarshal([]byte(`{"key":"X","value":"v"}`), &legacy); err != nil || legacy.Disabled {
		t.Fatalf("legacy JSON should default disabled=false: %+v err=%v", legacy, err)
	}

	env := &Environment{ID: "env-d", Name: "env", Variables: []Variable{
		{Key: "pending", Value: "", PendingValue: true},
		{Key: "tok", Value: "secret-token-value", Secret: true},
	}}
	r := Request{Method: MethodGet, URL: "https://example.com/a",
		Headers: []Header{
			{Key: "X-Disabled-Pending", Value: "{{pending}}", Disabled: true},
			{Key: "X-Disabled-Secret", Value: "{{tok}}", Disabled: true},
			{Key: "X-Live", Value: "live"},
		}}
	f, err := FreezeRequest(r, env)
	if err != nil {
		t.Fatalf("disabled pending header must not block freeze: %v", err)
	}
	if len(f.Headers) != 1 || f.Headers[0].Key != "X-Live" {
		t.Fatalf("disabled headers entered FrozenRequest: %+v", f.Headers)
	}
	if len(f.SecretSources) != 0 {
		t.Fatalf("disabled secret header leaked a secret source: %+v", f.SecretSources)
	}
	// collectSecretSources must skip disabled secret headers as well.
	srcs, _ := collectSecretSources(r, env)
	if len(srcs) != 0 {
		t.Fatalf("collectSecretSources included disabled header: %+v", srcs)
	}
}
