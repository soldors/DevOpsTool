package main

// D31/D33/D36 · -live API 桥：接基线 apicfg.Store + httpsvc.Service + audit.Service。
//
// 只在 -live 初始化（dataDir）。Demo 不联网，保持 mockService。
// 发送：把 UI 快照转 apicfg.Request（解析 {{var}}），FreezeRequest 冻结，后台
// httpsvc.Send(ctx, frozen, secrets, limit)；本地 sendID ↔ 后端 RequestID 映射；
// 取消用创建时的 context cancel。终态记一条脱敏审计（唯一记账方）。

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/audit"
	"opstool/internal/core/httpsvc"
)

// apiLive 是 -live 下的 API 服务桥。
type apiLive struct {
	ctx     context.Context
	cancel  context.CancelFunc
	store   *apicfg.Store
	events  *core.Dispatcher
	service *httpsvc.Service
	audit   *audit.Service

	mu      sync.Mutex
	runs    map[int]context.CancelFunc // sendID → cancel
	backend map[int]string             // sendID → 后端 RequestID
	started map[int]time.Time
	wg      sync.WaitGroup
}

// openAPILive 打开 API 配置并创建 httpsvc 服务。
func openAPILive(dir string, events *core.Dispatcher, auditSvc *audit.Service) (*apiLive, error) {
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	svc := httpsvc.NewService(events)
	return &apiLive{
		ctx: ctx, cancel: cancel, store: store, events: events,
		service: svc, audit: auditSvc,
		runs: map[int]context.CancelFunc{}, backend: map[int]string{}, started: map[int]time.Time{},
	}, nil
}

func (b *apiLive) close() {
	b.cancel()
	b.service.Close()
	b.wg.Wait()
}

// seedIfEmpty 在配置为空时写入一个演示集合/环境/匿名请求（便于首启可用）。
func (b *apiLive) seedIfEmpty() {
	if len(b.store.ListCollections()) > 0 {
		return
	}
	_ = b.store.SaveEnvironment(apicfg.Environment{
		ID: "env-local", Name: "本机回环",
		Variables: []apicfg.Variable{{Key: "base_url", Value: "http://127.0.0.1:8080"}},
	})
	_ = b.store.SaveCollection(apicfg.Collection{ID: "coll-demo", Name: "演示集合"})
	_ = b.store.SaveRequest(apicfg.Request{
		ID: "req-demo", CollectionID: "coll-demo", Name: "回环健康检查",
		Method: apicfg.MethodGet, URL: "{{base_url}}/health",
		Headers: []apicfg.Header{{Key: "Accept", Value: "application/json"}},
		AuthStyle: apicfg.AuthNone,
	})
}

// loadIntoUI 把 apicfg 的集合/环境/请求灌入 UI 视图状态。
func (b *apiLive) loadIntoUI(a *apiState) {
	a.liveMode = true
	a.collections = nil
	for _, c := range b.store.ListCollections() {
		ac := apiCollection{id: c.ID, name: c.Name}
		for _, r := range b.store.ListRequests(c.ID) {
			spec := apiRequestSpec{id: r.ID, name: r.Name, method: string(r.Method), url: r.URL, body: r.Body, auth: string(r.AuthStyle), credRef: string(r.CredentialRef)}
			for _, h := range r.Headers {
				spec.headers = append(spec.headers, apiHeader{key: h.Key, value: h.Value, secret: h.Secret})
			}
			ac.reqs = append(ac.reqs, spec)
		}
		a.collections = append(a.collections, ac)
	}
	a.environments = nil
	for _, e := range b.store.ListEnvironments() {
		ae := apiEnvironment{id: e.ID, name: e.Name}
		for _, v := range e.Variables {
			ae.vars = append(ae.vars, apiVar{key: v.Key, value: v.Value, secret: v.Secret})
		}
		a.environments = append(a.environments, ae)
	}
	if len(a.collections) > 0 {
		a.activeColl = 0
		a.activeEnv = 0
		if len(a.collections[0].reqs) > 0 {
			a.activeReq = 0
			spec := a.collections[0].reqs[0]
			a.method, a.url, a.body = spec.method, spec.url, spec.body
			a.headers = append([]apiHeader(nil), spec.headers...)
		}
	}
}

// sendLiveAPI 冻结请求并后台发送；响应回投 UI。
func (d *nativeWindow) sendLiveAPI(sendID int, snap apiSendSnapshot) {
	b := d.live.api
	if b == nil {
		d.app.api.pending = false
		d.setToast("未启用 -live API")
		d.invalidate()
		return
	}
	a := &d.app.api
	// 构建 apicfg.Request（解析 {{var}}：用 UI 环境变量）。
	req := apicfg.Request{
		ID: "ui-send", CollectionID: "", Name: "ui", Method: apicfg.RequestMethod(snap.method),
		URL: snap.url, Body: snap.body, AuthStyle: apicfg.AuthStyle(snap.auth),
	}
	for _, h := range snap.headers {
		req.Headers = append(req.Headers, apicfg.Header{Key: h.key, Value: h.value, Secret: h.secret})
	}
	env := b.storeEnvFor(snap.envID)
	frozen, err := apicfg.FreezeRequest(req, env)
	if err != nil {
		a.pending = false
		a.sent = true
		a.response = &apiResponse{reqID: sendID, err: err.Error(), errKind: "invalid"}
		d.invalidate()
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.mu.Lock()
	b.runs[sendID] = cancel
	b.started[sendID] = time.Now()
	b.mu.Unlock()
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		started := time.Now()
		id, resp, sendErr := b.service.Send(ctx, frozen, core.Secrets{}, 0)
		b.mu.Lock()
		b.backend[sendID] = string(id)
		delete(b.runs, sendID)
		b.mu.Unlock()
		d.postToUI(func() {
			d.onLiveAPIResult(sendID, frozen, resp, sendErr, started)
		})
	}()
	d.invalidate()
}

// cancelLiveAPI 取消进行中的 live 请求。
func (d *nativeWindow) cancelLiveAPI() {
	b := d.live.api
	if b == nil {
		return
	}
	a := &d.app.api
	b.mu.Lock()
	if cancel, ok := b.runs[a.activeSendID]; ok {
		cancel()
	}
	b.mu.Unlock()
	// 终态由 send goroutine 回投为 canceled；这里仅提示。
	d.setToast("正在取消请求…")
}

// onLiveAPIResult 处理 httpsvc 响应，按 sendID 归属并记审计。
func (d *nativeWindow) onLiveAPIResult(sendID int, frozen apicfg.FrozenRequest, resp *httpsvc.Response, err error, started time.Time) {
	a := &d.app.api
	if a.activeSendID != sendID {
		return // 旧请求结果作废
	}
	a.pending = false
	a.sent = true
	out := &apiResponse{reqID: sendID}
	var state string
	if err != nil {
		ce, _ := err.(*core.Error)
		out.err = err.Error()
		out.errKind = "failed"
		if ce != nil {
			out.err = ce.Message
			switch ce.Kind {
			case core.ErrCanceled:
				out.errKind = "canceled"
				state = "canceled"
			case core.ErrTimeout:
				out.errKind = "timeout"
				state = "failed"
			default:
				state = "failed"
			}
		} else {
			state = "failed"
		}
	} else if resp != nil {
		out.status = resp.StatusText
		out.code = resp.StatusCode
		out.body = resp.BodyPreview
		out.size = int(resp.BodyBytes)
		out.total = resp.TotalBytes
		out.truncate = resp.Truncated
		out.elapsed = resp.Elapsed
		out.tls = resp.RemoteTLS
		for _, h := range resp.Headers {
			out.headers = append(out.headers, apiHeader{key: h.Key, value: h.Value, secret: h.Secret})
		}
		state = "succeeded"
	}
	a.response = out
	d.recordAPIAudit(sendID, frozen, out, state, started)
	if d.app.module == moduleAPI {
		d.invalidate()
	}
}

// recordAPIAudit 记录一条脱敏 API 审计（模块 api，动作 http-request，RefID=sendID 映射）。
func (d *nativeWindow) recordAPIAudit(sendID int, frozen apicfg.FrozenRequest, out *apiResponse, state string, started time.Time) {
	b := d.live.api
	if b == nil || b.audit == nil {
		return
	}
	rec := audit.Record{
		ID:       core.NewID("audit"),
		Module:   audit.ModuleAPI,
		Action:   "http-request",
		RefID:    fmt.Sprintf("send-%d", sendID),
		Target:   sanitizeAPITarget(frozen.Method, frozen.URL),
		Source:   audit.SourceLocal,
		State:    state,
		StartedAt: started,
		FinishedAt: time.Now(),
		Counts:   map[string]int64{"bytes": int64(out.size)},
	}
	if out != nil && out.err != "" {
		rec.Message = out.err
	}
	if out != nil && out.elapsed > 0 {
		rec.Duration = out.elapsed
	}
	_, _ = b.audit.RecordOnce(rec)
}

// sanitizeAPITarget 生成不含凭据/查询值的脱敏目标（方法 + 主机路径）。
func sanitizeAPITarget(method apicfg.RequestMethod, rawURL string) string {
	scheme := ""
	rest := rawURL
	if i := indexOf(rawURL, "://"); i >= 0 {
		scheme = rawURL[:i]
		rest = rawURL[i+3:]
	}
	// 去除 userinfo 与查询串。
	if at := indexOf(rest, "@"); at >= 0 {
		rest = rest[at+1:]
	}
	if q := indexOf(rest, "?"); q >= 0 {
		rest = rest[:q] + "?…"
	}
	if scheme != "" {
		return string(method) + " " + scheme + "://" + rest
	}
	return string(method) + " " + rest
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// storeEnvFor 返回 apicfg 环境对象（按 UI 环境 ID）。
func (b *apiLive) storeEnvFor(envID string) *apicfg.Environment {
	if envID == "" {
		return nil
	}
	if e, ok := b.store.GetEnvironment(envID); ok {
		return &e
	}
	return nil
}
