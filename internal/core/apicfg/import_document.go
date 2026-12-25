package apicfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"opstool/internal/core"
	"regexp"
	"sort"
	"strings"
	"time"
)

const MaxImportBytes = 8 << 20

type ImportPlan struct {
	Name     string
	Requests []Request
	Warnings []string
}

func (p *ImportPlan) warn(s string) {
	for _, v := range p.Warnings {
		if s == v {
			return
		}
	}
	p.Warnings = append(p.Warnings, s)
}
func importSensitive(k string) bool {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "cookie", "set-cookie", "authorization", "proxy-authorization", "x-api-key", "api-key", "apikey", "api_key", "access_token", "refresh_token", "client_secret", "accesstoken", "refreshtoken", "clientsecret", "password", "token", "secret", "x-auth-token":
		return true
	}
	return false
}
func removeImportedSecrets(value any) bool {
	changed := false
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if removeImportedSecrets(item) {
				changed = true
			}
		}
	case map[string]any:
		for k, item := range v {
			if importSensitive(k) {
				delete(v, k)
				changed = true
			} else if removeImportedSecrets(item) {
				changed = true
			}
		}
	}
	return changed
}

func importMethod(m string) bool {
	switch strings.ToUpper(m) {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	}
	return false
}
func (p *ImportPlan) add(r Request) {
	r.URL = strings.TrimSpace(r.URL)
	parsed, e := url.Parse(varPattern.ReplaceAllString(r.URL, "variable"))
	if e != nil || parsed.User != nil || r.URL == "" || (!strings.HasPrefix(r.URL, "{{") && (parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http"))) {
		p.warn("已跳过地址无效或带用户信息的请求")
		return
	}
	for k := range parsed.Query() {
		if importSensitive(k) {
			p.warn("已跳过 URL 含敏感参数的请求")
			return
		}
	}
	if !importMethod(string(r.Method)) {
		p.warn("已跳过不支持的方法")
		return
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		r.Name = string(r.Method) + " " + parsed.Path
	}
	if r.BodyType == "json" && r.Body != "" {
		dec := json.NewDecoder(strings.NewReader(r.Body))
		dec.UseNumber()
		var obj any
		if dec.Decode(&obj) == nil && removeImportedSecrets(obj) {
			data, _ := json.Marshal(obj)
			r.Body = string(data)
			p.warn("已移除 JSON 中的敏感字段，请检查正文")
		}
	}
	p.Requests = append(p.Requests, r)
}
func (p *ImportPlan) postman(items []postmanItem, prefix string, depth int) error {
	if len(prefix) > 4096 {
		return errors.New("集合目录名称过长")
	}
	if depth > 32 {
		return errors.New("集合目录超过 32 层")
	}
	for _, it := range items {
		if len(it.Item) > 0 {
			if e := p.postman(it.Item, prefix+it.Name+" / ", depth+1); e != nil {
				return e
			}
			continue
		}
		var q postmanRequest
		var raw string
		if json.Unmarshal(it.Request, &raw) == nil {
			q.Method = "GET"
		} else if json.Unmarshal(it.Request, &q) != nil {
			p.warn("已跳过无效请求")
			continue
		} else if json.Unmarshal(q.URL, &raw) != nil {
			var u struct{ Raw string }
			_ = json.Unmarshal(q.URL, &u)
			raw = u.Raw
		}
		r := Request{Name: prefix + it.Name, URL: raw, Method: RequestMethod(strings.ToUpper(q.Method)), BodyType: "none"}
		for _, h := range q.Header {
			if h.Disabled {
				continue
			}
			if importSensitive(h.Key) || strings.TrimSpace(h.Key) == "" || strings.ContainsAny(h.Key+h.Value, "\r\n") {
				p.warn("已忽略敏感或无效请求头")
				continue
			}
			r.Headers = append(r.Headers, Header{Key: h.Key, Value: h.Value})
		}
		switch q.Body.Mode {
		case "raw":
			r.Body = q.Body.Raw
			r.BodyType = "raw"
			if isXMLBody(importContentType(r.Headers), r.Body) {
				r.BodyType = "xml"
			} else if json.Valid([]byte(r.Body)) {
				r.BodyType = "json"
			}
		case "formdata", "urlencoded":
			fields := q.Body.Urlencoded
			r.BodyType = "urlencoded"
			if q.Body.Mode == "formdata" {
				fields = q.Body.Formdata
				r.BodyType = "multipart"
			}
			var lines []string
			for _, kv := range fields {
				if kv.Disabled {
					continue
				}
				if kv.Type == "file" || importSensitive(kv.Key) {
					p.warn("文件和敏感表单字段需手动补充")
					continue
				}
				if q.Body.Mode == "urlencoded" {
					value := kv.Value
					if !varPattern.MatchString(value) {
						value = url.QueryEscape(value)
					}
					lines = append(lines, url.QueryEscape(kv.Key)+"="+value)
				} else if !strings.ContainsAny(kv.Key+kv.Value, "\r\n") {
					lines = append(lines, kv.Key+"="+kv.Value)
				} else {
					p.warn("多行表单字段需手动补充")
				}
			}
			r.Body = strings.Join(lines, "\n")
		case "", "none":
		default:
			p.warn("已跳过不支持的请求体")
			continue
		}
		p.add(r)
		if len(p.Requests) > 2000 {
			return errors.New("单次最多导入 2000 个请求")
		}
	}
	return nil
}

var openParam = regexp.MustCompile("\\{([^{}]+)\\}")

func openTemplate(v string) string { return openParam.ReplaceAllString(v, "{{$1}}") }
func (p *ImportPlan) openAPI(d openDoc) error {
	p.Name = d.Info.Title
	base := "{{baseUrl}}"
	if len(d.Servers) > 0 && d.Servers[0].URL != "" {
		base = openTemplate(d.Servers[0].URL)
		if strings.HasPrefix(base, "/") {
			base = "{{baseUrl}}" + base
		}
	} else if d.Host != "" {
		scheme := "https"
		if len(d.Schemes) > 0 {
			scheme = d.Schemes[0]
		}
		base = scheme + "://" + d.Host + d.BasePath
	} else {
		base += d.BasePath
	}
	if strings.Contains(base, "{{") {
		p.warn("请先配置服务器地址变量")
	}
	paths := make([]string, 0, len(d.Paths))
	for path := range d.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		entries := d.Paths[path]
		var common []openParameter
		_ = json.Unmarshal(entries["parameters"], &common)
		for _, method := range []string{"get", "post", "put", "patch", "delete", "head", "options"} {
			data, ok := entries[method]
			if !ok {
				continue
			}
			var op openOperation
			if json.Unmarshal(data, &op) != nil || string(data) == "null" {
				p.warn("已跳过格式无效的操作")
				continue
			}
			r := Request{Name: op.OperationID, URL: strings.TrimRight(base, "/") + "/" + strings.TrimLeft(openTemplate(path), "/"), Method: RequestMethod(strings.ToUpper(method)), BodyType: "none"}
			if r.Name == "" {
				r.Name = op.Summary
			}
			var query []string
			for _, param := range append(common, op.Parameters...) {
				if param.Name == "" || importSensitive(param.Name) {
					continue
				}
				value := "{{" + param.Name + "}}"
				if param.Example != nil {
					value = fmt.Sprint(param.Example)
				} else if param.Default != nil {
					value = fmt.Sprint(param.Default)
				}
				switch param.In {
				case "query":
					if !strings.Contains(value, "{{") {
						value = url.QueryEscape(value)
					}
					query = append(query, url.QueryEscape(param.Name)+"="+value)
				case "header":
					if !strings.ContainsAny(param.Name+value, "\r\n") {
						r.Headers = append(r.Headers, Header{Key: param.Name, Value: value})
					}
				case "body":
					if v, ok := param.Schema["example"]; ok {
						b, _ := json.Marshal(v)
						r.Body = string(b)
						r.BodyType = "json"
					}
				}
			}
			if len(query) > 0 {
				r.URL += "?" + strings.Join(query, "&")
			}
			if op.RequestBody != nil {
				found := false
				if body, ok := op.RequestBody.Content["application/json"]; ok {
					v := body.Example
					if v == nil {
						v = body.Schema["example"]
					}
					r.BodyType = "json"
					if v != nil {
						b, _ := json.Marshal(v)
						r.Body = string(b)
					} else {
						p.warn("无 JSON 示例的请求需补充正文")
					}
					found = true
				}
				if !found {
					for _, ct := range []string{"application/xml", "text/xml", "application/soap+xml"} {
						if body, ok := op.RequestBody.Content[ct]; ok {
							r.BodyType = "xml"
							if s, ok := body.Example.(string); ok {
								r.Body = s
							} else if s, ok := body.Schema["example"].(string); ok {
								r.Body = s
							}
							found = true
							break
						}
					}
				}
				if !found {
					p.warn("非 JSON 或 XML 的请求体需手动配置")
				}
			}
			p.add(r)
			if len(p.Requests) > 2000 {
				return errors.New("单次最多导入 2000 个请求")
			}
		}
	}
	return nil
}

func ImportDocument(data []byte) (ImportPlan, error) {
	var p ImportPlan
	if len(data) > MaxImportBytes {
		return p, errors.New("导入文件超过 8 MiB")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var doc openDoc
	if json.Unmarshal(data, &doc) != nil {
		return p, errors.New("请选择有效的 Postman 或 OpenAPI JSON 文件")
	}
	if strings.HasPrefix(doc.OpenAPI, "3.") || doc.Swagger == "2.0" {
		if err := p.openAPI(doc); err != nil {
			return ImportPlan{}, err
		}
	} else {
		var post postmanDoc
		if json.Unmarshal(data, &post) != nil || len(post.Item) == 0 {
			return p, errors.New("不支持的格式或集合为空")
		}
		p.Name = post.Info.Name
		if err := p.postman(post.Item, "", 0); err != nil {
			return ImportPlan{}, err
		}
	}
	if len(p.Requests) == 0 {
		return p, errors.New("没有可导入的请求")
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = "导入集合"
	}
	seen := map[string]bool{}
	counts := map[string]int{}
	for i := range p.Requests {
		r := &p.Requests[i]
		base := r.Name
		k := strings.ToLower(base)
		for seen[strings.ToLower(r.Name)] {
			counts[k]++
			r.Name = fmt.Sprintf("%s (%d)", base, counts[k]+1)
		}
		seen[strings.ToLower(r.Name)] = true
	}
	return p, nil
}

// 校验和写盘作为一次提交，任何失败均保留旧集合。
func (s *Store) ImportCollection(plan ImportPlan) (Collection, []Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	c := Collection{ID: core.NewID("coll"), Name: strings.TrimSpace(plan.Name), CreatedAt: now, UpdatedAt: now}
	if c.Name == "" || len(plan.Requests) == 0 || len(plan.Requests) > 2000 {
		return Collection{}, nil, errors.New("集合无效")
	}
	for _, other := range s.colls {
		if strings.EqualFold(c.Name, other.Name) {
			return Collection{}, nil, errors.New("同名集合已存在，请更换名称")
		}
	}
	next := s.snapshotEnv()
	next.Collections = append(next.Collections, c)
	reqs := append([]Request(nil), plan.Requests...)
	names := map[string]bool{}
	for i := range reqs {
		r := &reqs[i]
		name := strings.ToLower(strings.TrimSpace(r.Name))
		if name == "" || names[name] || !importMethod(string(r.Method)) || strings.TrimSpace(r.URL) == "" {
			return Collection{}, nil, errors.New("集合内请求无效或重名")
		}
		names[name] = true
		r.ID = core.NewID("reqcfg")
		r.CollectionID = c.ID
		r.CreatedAt = now
		r.UpdatedAt = now
	}
	next.Requests = append(next.Requests, reqs...)
	err := s.writeAll(next, func() {
		s.colls[c.ID] = c
		for _, r := range reqs {
			s.reqs[r.ID] = r
		}
	})
	return c, reqs, err
}

func importContentType(headers []Header) string {
	for _, h := range headers {
		if strings.EqualFold(strings.TrimSpace(h.Key), "Content-Type") {
			return strings.ToLower(h.Value)
		}
	}
	return ""
}

// isXMLBody 识别 XML/SOAP 内容类型或以 < 开头的正文（兼容 UTF-8 BOM）。
func isXMLBody(contentType, body string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "xml") || strings.Contains(ct, "soap") {
		return true
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	return strings.HasPrefix(trimmed, "<")
}
