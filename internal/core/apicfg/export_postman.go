package apicfg

import (
	"bytes"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

const postmanExportSchema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

type postmanExportDoc struct {
	Info struct {
		Name        string `json:"name"`
		Schema      string `json:"schema"`
		Description string `json:"description,omitempty"`
	} `json:"info"`
	Item []postmanExportItem `json:"item"`
}

type postmanExportItem struct {
	Name    string                `json:"name"`
	Item    []postmanExportItem   `json:"item,omitempty"`
	Request *postmanExportRequest `json:"request,omitempty"`
}

type postmanExportRequest struct {
	Method      string            `json:"method"`
	URL         json.RawMessage   `json:"url"`
	Header      []postmanExportKV `json:"header"`
	Body        postmanExportBody `json:"body"`
	Auth        map[string]any    `json:"auth,omitempty"`
	Description string            `json:"description,omitempty"`
}

type postmanExportKV struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Type     string `json:"type,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

type postmanExportBody struct {
	Mode       string            `json:"mode,omitempty"`
	Raw        string            `json:"raw,omitempty"`
	Urlencoded []postmanExportKV `json:"urlencoded,omitempty"`
	Formdata   []postmanExportKV `json:"formdata,omitempty"`
}

func postmanSecretHeaderValue(key string) string {
	lower := strings.ToLower(strings.TrimSpace(key))
	switch lower {
	case "authorization", "proxy-authorization":
		return "<YOUR_TOKEN>"
	case "cookie", "set-cookie":
		return "<YOUR_COOKIE>"
	case "x-api-key", "api-key", "apikey", "api_key":
		return "<YOUR_API_KEY>"
	}
	return "<YOUR_SECRET>"
}

func postmanExportHeaders(req Request) ([]postmanExportKV, bool) {
	out := make([]postmanExportKV, 0, len(req.Headers))
	redacted := false
	for _, h := range req.Headers {
		if h.Disabled {
			continue
		}
		if h.Secret || importSensitive(h.Key) {
			out = append(out, postmanExportKV{Key: h.Key, Value: postmanSecretHeaderValue(h.Key), Type: "text"})
			redacted = true
			continue
		}
		if strings.TrimSpace(h.Key) == "" || strings.ContainsAny(h.Key+h.Value, "\r\n") {
			continue
		}
		out = append(out, postmanExportKV{Key: h.Key, Value: h.Value, Type: "text"})
	}
	return out, redacted
}

func postmanExportAuth(req Request) map[string]any {
	switch req.AuthStyle {
	case AuthBearer:
		return map[string]any{"type": "bearer", "bearer": []map[string]any{{"key": "token", "value": "<YOUR_TOKEN>", "type": "string"}}}
	case AuthBasic:
		return map[string]any{"type": "basic", "basic": []map[string]any{
			{"key": "username", "value": "<YOUR_USERNAME>", "type": "string"},
			{"key": "password", "value": "<YOUR_PASSWORD>", "type": "string"},
		}}
	case AuthAPIKey:
		return map[string]any{"type": "apikey", "apikey": []map[string]any{
			{"key": "key", "value": "X-API-Key", "type": "string"},
			{"key": "value", "value": "<YOUR_API_KEY>", "type": "string"},
			{"key": "in", "value": "header", "type": "string"},
		}}
	}
	return nil
}

func postmanUUIDLike(id string) string { return id }

func postmanRedactJSONBody(body string) (string, bool) {
	var v any
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return body, false
	}
	if !removeImportedSecrets(v) {
		return body, false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return body, true
	}
	return string(b), true
}

func postmanExportBodyFor(req Request) postmanExportBody {
	kind := normalizeBodyTypeForExport(req.BodyType)
	switch kind {
	case "none":
		return postmanExportBody{Mode: "none"}
	case "urlencoded":
		var fields []postmanExportKV
		for _, part := range strings.Split(strings.ReplaceAll(req.Body, "\r\n", "\n"), "&") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			k, v, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			if uk, err := url.QueryUnescape(k); err == nil {
				k = uk
			}
			if uv, err := url.QueryUnescape(v); err == nil {
				v = uv
			}
			fields = append(fields, postmanExportKV{Key: k, Value: v, Type: "text"})
		}
		return postmanExportBody{Mode: "urlencoded", Urlencoded: fields}
	case "multipart":
		var fields []postmanExportKV
		for _, line := range strings.Split(strings.ReplaceAll(req.Body, "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			fields = append(fields, postmanExportKV{Key: strings.TrimSpace(k), Value: v, Type: "text"})
		}
		return postmanExportBody{Mode: "formdata", Formdata: fields}
	default:
		body := req.Body
		if kind == "json" {
			body, _ = postmanRedactJSONBody(body)
		}
		return postmanExportBody{Mode: "raw", Raw: body}
	}
}

func normalizeBodyTypeForExport(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "", "json":
		return "json"
	case "xml", "raw", "urlencoded", "multipart", "none":
		return strings.ToLower(strings.TrimSpace(t))
	}
	return "json"
}

func postmanExportRequestItem(req Request) postmanExportItem {
	headers, redacted := postmanExportHeaders(req)
	rawURL, _ := json.Marshal(req.URL)
	desc := ""
	if redacted || postmanExportAuth(req) != nil {
		desc = "凭据已脱敏：受保护请求头/认证以占位符（如 <YOUR_TOKEN>）表示，请补充后再使用。"
	}
	return postmanExportItem{Name: req.Name, Request: &postmanExportRequest{
		Method: string(req.Method), URL: rawURL, Header: headers, Body: postmanExportBodyFor(req),
		Auth: postmanExportAuth(req), Description: desc,
	}}
}

// ExportPostmanCollection 导出 Postman Collection v2.1 JSON。
// root 是顶层集合，subFolders 是以 ParentID 相连的子孙文件夹，requests 是
// 这些集合下的请求。受保护请求头/认证只输出安全占位符，禁用的请求头不导出。
func ExportPostmanCollection(root Collection, subFolders []Collection, requests []Request) ([]byte, error) {
	doc := postmanExportDoc{}
	doc.Info.Name = root.Name
	doc.Info.Schema = postmanExportSchema
	doc.Info.Description = "由 OpsTool 脱敏导出：受保护请求头与认证已替换为占位符（如 <YOUR_TOKEN>），请勿在未补充凭据前直接发送。"
	byParent := map[string][]Collection{}
	for _, c := range subFolders {
		if c.ID == root.ID {
			continue
		}
		byParent[c.ParentID] = append(byParent[c.ParentID], c)
	}
	reqByColl := map[string][]Request{}
	for _, r := range requests {
		reqByColl[r.CollectionID] = append(reqByColl[r.CollectionID], r)
	}
	for k := range byParent {
		sort.SliceStable(byParent[k], func(i, j int) bool { return byParent[k][i].Name < byParent[k][j].Name })
	}
	for k := range reqByColl {
		sort.SliceStable(reqByColl[k], func(i, j int) bool { return reqByColl[k][i].Name < reqByColl[k][j].Name })
	}
	seen := map[string]bool{}
	var build func(parent string) []postmanExportItem
	build = func(parent string) []postmanExportItem {
		if seen[parent] {
			return nil
		}
		seen[parent] = true
		var items []postmanExportItem
		for _, r := range reqByColl[parent] {
			items = append(items, postmanExportRequestItem(r))
		}
		for _, c := range byParent[parent] {
			items = append(items, postmanExportItem{Name: c.Name, Item: build(c.ID)})
		}
		return items
	}
	doc.Item = build(root.ID)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
