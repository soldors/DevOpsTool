package apicfg

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImportDocumentFormats(t *testing.T) {
	type wantRequest struct {
		method RequestMethod
		url    string
		name   string
	}
	for _, tt := range []struct {
		format     string
		doc        string
		collection string
		want       []wantRequest
	}{
		{"PostmanV21", `{
 "info":{"name":"Orders","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
 "item":[{"name":"Transactions","item":[
 {"name":"Create","request":{"method":"POST","url":{"raw":"https://api.example.test/orders"},
 "header":[
 {"key":"Content-Type","value":"application/json"},
 {"key":"X-Trace","value":"test-id"},
 {"key":"X-Disabled","value":"skip","disabled":true},
 {"key":"aUtHoRiZaTiOn","value":"Bearer do-not-import"},
 {"key":"Cookie","value":"session=do-not-import"}],
 "body":{"mode":"raw","raw":"{\"count\":2}","options":{"raw":{"language":"json"}}}}},
 {"name":"List","request":{"method":"GET","url":"https://api.example.test/orders?limit=10"}}
 ]}]
 }`, "Orders", []wantRequest{
			{MethodPost, "https://api.example.test/orders", "Create"},
			{MethodGet, "https://api.example.test/orders?limit=10", "List"},
		}},
		{"OpenAPI3", `{
 "openapi":"3.0.3","info":{"title":"Inventory","version":"1"},
 "servers":[{"url":"https://example.test/v1/"}],
 "paths":{"/items":{"get":{"operationId":"listItems","responses":{"200":{"description":"OK"}}}}}
 }`, "Inventory", []wantRequest{{MethodGet, "https://example.test/v1/items", "listItems"}}},
		{"Swagger2", `{
 "swagger":"2.0","info":{"title":"Legacy","version":"1"},
 "host":"legacy.example.test:8443","schemes":["https"],"basePath":"/api",
 "paths":{"/check":{"post":{"operationId":"checkStatus","responses":{"200":{"description":"OK"}}}}}
 }`, "Legacy", []wantRequest{{MethodPost, "https://legacy.example.test:8443/api/check", "checkStatus"}}},
	} {
		t.Run(tt.format, func(t *testing.T) {
			plan, err := ImportDocument([]byte(tt.doc))
			if err != nil {
				t.Fatal(err)
			}
			if plan.Name != tt.collection || len(plan.Requests) != len(tt.want) {
				t.Fatalf("collection %q, %d requests; want %q, %d", plan.Name, len(plan.Requests), tt.collection, len(tt.want))
			}
			for _, want := range tt.want {
				var req *Request
				for i := range plan.Requests {
					if plan.Requests[i].URL == want.url {
						req = &plan.Requests[i]
						break
					}
				}
				if req == nil {
					t.Fatalf("missing URL %q", want.url)
				}
				if req.Method != want.method || !strings.Contains(req.Name, want.name) {
					t.Fatalf("got %s %q; want %s with name containing %q", req.Method, req.Name, want.method, want.name)
				}
				if tt.format != "PostmanV21" || want.method != MethodPost {
					continue
				}
				var payload struct{ Count int }
				if err := json.Unmarshal([]byte(req.Body), &payload); err != nil || payload.Count != 2 {
					t.Fatalf("JSON body %q: %v", req.Body, err)
				}
				trace := false
				for _, h := range req.Headers {
					switch strings.ToLower(h.Key) {
					case "x-trace":
						trace = h.Value == "test-id"
					case "authorization", "cookie", "x-disabled":
						t.Errorf("unexpected imported header %q", h.Key)
					}
				}
				if !trace {
					t.Error("lost ordinary header X-Trace")
				}
				if strings.Contains(strings.Join(plan.Warnings, "\n"), "do-not-import") {
					t.Error("warning disclosed protected header value")
				}
			}
		})
	}
}

func TestImportDocumentInvalidOrEmpty(t *testing.T) {
	for _, tt := range []struct{ name, doc string }{
		{"Blank", ""},
		{"Malformed", `{"info":`},
		{"Unsupported", `{"other":true}`},
		{"EmptyPostman", `{"info":{"name":"Empty"},"item":[]}`},
		{"EmptyFolder", `{"info":{"name":"Folders"},"item":[{"name":"empty","item":[]}]}`},
		{"EmptyOpenAPI", `{"openapi":"3.0.3","info":{"title":"Empty"},"paths":{}}`},
		{"EmptySwagger", `{"swagger":"2.0","host":"example.test","paths":{}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ImportDocument([]byte(tt.doc)); err == nil {
				t.Fatal("expected import failure")
			}
		})
	}
}

func TestImportDocumentSecretRemoval(t *testing.T) {
	var p ImportPlan
	p.add(Request{URL: "https://example.test", Method: MethodPost, BodyType: "json", Body: "[{\"password\":\"do-not-import\",\"id\":9007199254740993}]"})
	if len(p.Warnings) == 0 || len(p.Requests) != 1 || p.Requests[0].Body != "[{\"id\":9007199254740993}]" {
		t.Fatal("sensitive field or numeric precision")
	}
}
