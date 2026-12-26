package apicfg

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExportPostmanCollectionRedactedRoundTrip(t *testing.T) {
	root := Collection{ID: "root", Name: "Orders API"}
	child := Collection{ID: "child", Name: "Users", ParentID: "root"}
	grand := Collection{ID: "grand", Name: "Admin", ParentID: "child"}
	reqs := []Request{
		{
			ID: "r1", CollectionID: "root", Name: "Create Order", Method: MethodPost,
			URL: "https://api.example.test/orders", BodyType: "json", Body: `{"name":"demo","n":1}`,
			Headers: []Header{
				{Key: "X-Trace", Value: "t-1"},
				{Key: "X-Disabled", Value: "do-not-export", Disabled: true},
				{Key: "Authorization", Value: "Bearer plaintext-secret", Secret: true},
			},
			AuthStyle: AuthBearer, CredentialRef: "cred-secret",
		},
		{ID: "r2", CollectionID: "child", Name: "Get User", Method: MethodGet, URL: "https://api.example.test/users/1", BodyType: "xml", Body: "<user><id>1</id></user>"},
		{ID: "r3", CollectionID: "grand", Name: "Delete User", Method: MethodDelete, URL: "https://api.example.test/users/2", BodyType: "urlencoded", Body: "a=1&b=2"},
		{ID: "r4", CollectionID: "grand", Name: "Upload User", Method: MethodPost, URL: "https://api.example.test/users/upload", BodyType: "multipart", Body: "f=hello\nx=1"},
	}
	data, err := ExportPostmanCollection(root, []Collection{child, grand}, reqs)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, secret := range []string{"plaintext-secret", "cred-secret", "do-not-export"} {
		if strings.Contains(s, secret) {
			t.Fatalf("export leaked %q", secret)
		}
	}
	if !strings.Contains(s, "<YOUR_TOKEN>") || !strings.Contains(s, "v2.1.0") {
		t.Fatalf("export missing placeholder/schema: %.200s", s)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if info, _ := doc["info"].(map[string]any); info["schema"] != postmanExportSchema {
		t.Fatalf("schema=%v", info["schema"])
	}
	plan, err := ImportDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Name != root.Name || len(plan.Requests) != len(reqs) {
		t.Fatalf("roundtrip name=%q requests=%d", plan.Name, len(plan.Requests))
	}
	byURL := map[string]Request{}
	for _, r := range plan.Requests {
		byURL[r.URL] = r
	}
	for _, orig := range reqs {
		got, ok := byURL[orig.URL]
		if !ok {
			t.Fatalf("roundtrip missing URL %q", orig.URL)
		}
		if got.Method != orig.Method || got.BodyType != orig.BodyType {
			t.Fatalf("roundtrip %s method=%s type=%s want %s/%s", orig.URL, got.Method, got.BodyType, orig.Method, orig.BodyType)
		}
		if orig.Name != "Create Order" && !strings.Contains(got.Name, orig.Name) {
			t.Fatalf("roundtrip name %q missing %q", got.Name, orig.Name)
		}
		if got.Body != orig.Body {
			// ImportDocument rebuilds urlencoded bodies as key=value lines.
			if got.BodyType != "urlencoded" || strings.ReplaceAll(got.Body, "\n", "&") != orig.Body {
				t.Fatalf("roundtrip body %q != %q", got.Body, orig.Body)
			}
		}
		if got.BodyType == "json" && strings.Contains(got.Body, "password") {
			t.Fatal("roundtrip retained sensitive JSON field")
		}
		for _, h := range got.Headers {
			if h.Key == "X-Disabled" || h.Key == "Authorization" {
				t.Fatalf("roundtrip kept protected header %q", h.Key)
			}
		}
	}
	// JSON body sensitive field is redacted at export, not just dropped by import.
	withPw := []Request{{ID: "r9", CollectionID: "root", Name: "Pw", Method: MethodPost, URL: "https://api.example.test/pw", BodyType: "json", Body: `{"username":"u","password":"pw-secret"}`}}
	if d2, e := ExportPostmanCollection(root, nil, withPw); e != nil || strings.Contains(string(d2), "pw-secret") {
		t.Fatalf("JSON password leaked: %q err=%v", string(d2), e)
	}
}
