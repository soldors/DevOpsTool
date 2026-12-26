package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"opstool/internal/core/apicfg"
	"opstool/internal/core/httpsvc"
)

type apiFlow = apicfg.Flow
type apiFile = httpsvc.UploadFile
type apiSessionKey struct{ env, route, origin string }
type apiSession struct {
	jar      *cookiejar.Jar
	vars     map[string]string
	disabled bool
}
type apiFlowRun struct {
	scope    apiSessionKey
	target   *url.URL
	session  *apiSession
	rules    map[string]string
	values   map[string]string
	cookies  []*http.Cookie
	missing  string
	download string
}

var apiVarKey = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$")
var apiExtractPath = regexp.MustCompile("^[$]?([.])?[a-zA-Z0-9_:-]+([.][a-zA-Z0-9_:-]+|\\[[0-9]+\\])*$|^[$]?\\[[0-9]+\\]([.][a-zA-Z0-9_:-]+|\\[[0-9]+\\])*$")

func apiRules(text string) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(text) == "" {
		return out, nil
	}
	for _, entry := range strings.Split(text, ";") {
		k, v, ok := strings.Cut(entry, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !ok || !apiVarKey.MatchString(k) || out[k] != "" || len(out) >= 32 {
			return nil, errors.New("变量名无效或重复，最多 32 条规则")
		}
		if h, header := strings.CutPrefix(v, "header:"); header {
			if h == "" || strings.ContainsAny(h, " \r\n\t:") {
				return nil, errors.New("请输入有效响应头名")
			}
		} else if x, xmlRule := strings.CutPrefix(v, "xml:"); xmlRule {
			if strings.TrimSpace(x) == "" || strings.ContainsAny(x, "\r\n") {
				return nil, errors.New("请输入有效 XML 路径，例如 xml://SessionId")
			}
		} else if !apiExtractPath.MatchString(v) {
			return nil, errors.New("示例 token=$.data.token;id=$.items[0].id;sid=xml://SessionId")
		}
		out[k] = v
	}
	return out, nil
}

func apiFlowURL(s apiSendSnapshot, env *apicfg.Environment) (apiSessionKey, *url.URL, error) {
	raw := varRefPattern.ReplaceAllStringFunc(s.url, func(ref string) string {
		k := varRefPattern.FindStringSubmatch(ref)[1]
		if v, ok := env.Value(k); ok && v != "" {
			return v
		}
		return ref
	})
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return apiSessionKey{}, nil, errors.New("请先填写有效的 HTTP 地址并配置主机变量")
	}
	return apiSessionKey{s.envID, s.sshRoute, u.Scheme + "://" + strings.ToLower(u.Host)}, u, nil
}

func (a *apiState) sessionFor(k apiSessionKey) *apiSession {
	if a.sessions == nil {
		a.sessions = map[apiSessionKey]*apiSession{}
	}
	if a.sessions[k] == nil {
		jar := newAPIJar()
		a.sessions[k] = &apiSession{jar: jar, vars: map[string]string{}}
	}
	return a.sessions[k]
}

// 仅在 UI 线程准备与提交会话。网络线程只能访问本次尝试的独立结果。
func (a *apiState) prepareFlow(s apiSendSnapshot, env *apicfg.Environment, req *apicfg.Request) (*apiFlowRun, *apicfg.Environment, map[string]string, error) {
	key, u, e := apiFlowURL(s, env)
	if e != nil {
		return nil, env, nil, e
	}
	session := a.sessionFor(key)
	rules, e := apiRules(s.flow.Extract)
	if e != nil {
		return nil, env, nil, e
	}
	run := &apiFlowRun{scope: key, target: u, session: session, rules: rules, download: s.download}
	for name := range rules {
		delete(session.vars, name)
	}
	if s.flow.Bearer != "" {
		if isProtectedAuthStyle(s.auth) {
			return nil, env, nil, errors.New("请先关闭原认证或清除联调 Bearer")
		}
		if _, ok := session.vars[s.flow.Bearer]; !ok {
			return nil, env, nil, errors.New("请先提取 Bearer 变量 " + s.flow.Bearer)
		}
		req.Headers = append(req.Headers, apicfg.Header{Key: "Authorization", Value: "Bearer {{" + s.flow.Bearer + "}}", Secret: true})
	}
	var copyEnv apicfg.Environment
	if env != nil {
		copyEnv = *env
		copyEnv.Variables = append([]apicfg.Variable(nil), env.Variables...)
	}
	refs := req.URL + "\n" + req.Body
	for _, h := range req.Headers {
		if h.Disabled {
			continue
		}
		refs += "\n" + h.Value
	}
	runtime := map[string]string{}
	for _, name := range apicfg.MissingVars(refs, nil) {
		v, ok := session.vars[name]
		if !ok {
			continue
		}
		if copyEnv.Has(name) {
			return nil, env, nil, errors.New("会话变量与环境变量重名：" + name)
		}
		copyEnv.Variables = append(copyEnv.Variables, apicfg.Variable{Key: name, Secret: true})
		runtime[name] = v
	}
	if len(runtime) > 0 {
		env = &copyEnv
	}
	return run, env, runtime, nil
}
func (r *apiFlowRun) capture(status int, h http.Header, body []byte, truncated bool) map[string]string {
	r.cookies = (&http.Response{Header: h}).Cookies()
	redactions := map[string]string{}
	for i, c := range r.cookies {
		redactions["cookie:"+itoa(i)] = c.Value
	}
	if len(r.rules) == 0 {
		return redactions
	}
	r.values = map[string]string{}
	var root any
	if !truncated && json.Valid(body) {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		_ = dec.Decode(&root)
	}
	for name, path := range r.rules {
		var val string
		if header, ok := strings.CutPrefix(path, "header:"); ok {
			val = h.Get(header)
		} else if xmlExpr, ok := strings.CutPrefix(path, "xml:"); ok {
			if !truncated {
				val, _ = xmlPathLookup(string(body), xmlExpr)
			}
		} else {
			v, _ := jsonPathLookup(root, strings.TrimPrefix(path, "$"))
			switch x := v.(type) {
			case string:
				val = x
			case json.Number, bool:
				val = fmt.Sprint(x)
			}
		}
		if val == "" || len(val) > 65536 || strings.ContainsAny(val, "\r\n\x00") {
			r.missing = name
			continue
		}
		r.values[name] = val
		redactions["var:"+name] = val
	}
	return redactions
}
func (r *apiFlowRun) commit(a *apiState, out *apiResponse) bool {
	if r == nil || out.err != "" || a.sessions[r.scope] != r.session || a.batch.cancel {
		return false
	}
	if !r.session.disabled && httpsvc.SecureSessionURL(r.target.String()) {
		r.session.jar.SetCookies(r.target, r.cookies)
	}
	if !apiBatchSuccess(out) || out.code >= 300 {
		return false
	}
	if r.missing != "" {
		return false
	}
	for k, v := range r.values {
		r.session.vars[k] = v
	}
	return true
}
func (r *apiFlowRun) wrap(ctx context.Context, raw string) (context.Context, error) {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Scheme+"://"+strings.ToLower(u.Host) != r.scope.origin {
		return nil, errors.New("变量解析改变了请求目标，已停止发送")
	}
	r.target = u
	opts := httpsvc.SessionOptions{NoRedirect: len(r.rules) > 0}
	if !r.session.disabled {
		opts.Cookies = r.session.jar.Cookies(u)
	}
	if len(r.rules) > 0 || (!r.session.disabled && httpsvc.SecureSessionURL(raw)) {
		opts.Capture = r.capture
	}
	return httpsvc.WithSession(ctx, opts), nil
}
func apiSessionNames(s *apiSession) string {
	var keys []string
	for k := range s.vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}

func newAPIJar() *cookiejar.Jar { jar, _ := cookiejar.New(nil); return jar }
