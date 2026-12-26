package main

// D31/D33/D36 · -live API 桥：接基线 apicfg.Store + httpsvc.Service + audit.Service。
//
// 只在 -live 初始化（dataDir）。Demo 不联网，保持 mockService。
// 发送：把 UI 快照转 apicfg.Request（解析 {{var}}），FreezeRequest 冻结，后台
// httpsvc.Send(ctx, frozen, secrets, limit)；本地 sendID ↔ 后端 RequestID 映射；
// 取消用创建时的 context cancel。终态记一条脱敏审计（唯一记账方）。

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"strings"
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
	service *httpsvc.Service
	audit   *audit.Service

	mu   sync.Mutex
	runs map[int]context.CancelFunc // sendID → cancel
	wg   sync.WaitGroup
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
		ctx: ctx, cancel: cancel, store: store,
		service: svc, audit: auditSvc,
		runs: map[int]context.CancelFunc{},
	}, nil
}

func (b *apiLive) close() {
	b.cancel()
	b.service.Close()
	b.wg.Wait()
}

// loadIntoUI 把 apicfg 的集合/环境/请求灌入 UI 视图状态。
func (b *apiLive) loadIntoUI(a *apiState) {
	*a = apiState{liveMode: true, method: "GET", authStyle: "none", activeColl: -1, activeReq: -1, activeEnv: -1, activeTabIndex: -1, historySel: -1}
	for _, c := range b.store.ListCollections() {
		ac := apiCollection{id: c.ID, name: c.Name, parentID: c.ParentID}
		for _, r := range b.store.ListRequests(c.ID) {
			ac.reqs = append(ac.reqs, apiSpecFromConfig(r))
		}
		a.collections = append(a.collections, ac)
	}
	a.environments = nil
	for _, e := range b.store.ListEnvironments() {
		ae := environmentView(e)
		a.environments = append(a.environments, ae)
	}
	// 启动只恢复目录和历史列表。用户打开请求后才填充编辑器。
	a.restoreAPIRoots()
	if len(a.environments) > 0 {
		a.activeEnv = 0
	}
	// 阶段二·1：重启后恢复持久化历史（已脱敏）。
	if hist := b.store.ListHistory(); len(hist) > 0 {
		a.loadHistoryFromStore(hist)
	}
	apiURLCaretEnd(a)
}

// sendLiveAPI 冻结请求并后台发送；响应回投 UI。
func (d *nativeWindow) sendLiveAPI(sendID int, snap apiSendSnapshot) {
	b := d.live.api
	if b == nil {
		d.app.api.pending = false
		d.app.api.activeSendID = 0
		d.setToast("未启用 -live API")
		d.invalidate()
		return
	}
	if err := validateAPIBody(snap.bodyType, snap.body); err != nil && !varRefPattern.MatchString(snap.body) {
		d.rejectAPISend(sendID, err.Error())
		return
	}
	req := snap.request()
	if isProtectedAuthStyle(string(req.AuthStyle)) && req.CredentialRef == "" {
		// D60：受保护认证但未绑定凭据引用 → 零出站（Codex 门禁）。
		d.rejectAPISend(sendID, "受保护认证需先绑定凭据引用")
		return
	}
	for _, h := range snap.headers {
		if h.disabled {
			continue
		}
		if isProtectedAPIHeader(h) {
			d.rejectAPISend(sendID, "受保护请求头尚未启用")
			return
		}
	}
	env := b.storeEnvFor(snap.envID)
	if len(snap.files) > 0 {
		expected, ok := d.app.api.fileScopes[d.app.api.fileDraftKey()]
		actual, _, urlErr := apiFlowURL(snap, env)
		if !ok || urlErr != nil || actual != expected {
			d.rejectAPISend(sendID, "附件目标已改变，请清空后重新添加")
			return
		}
		if snap.bodyType != apiBodyMultipart {
			d.rejectAPISend(sendID, "已选文件，请切回 multipart 或清空文件")
			return
		}
		req.Body = snap.body
	}
	run, env, runtimeValues, flowErr := d.app.api.prepareFlow(snap, env, &req)
	if flowErr != nil {
		d.rejectAPISend(sendID, flowErr.Error())
		return
	}
	d.app.api.flowRun = run
	resolver := d.authProv
	timeout := 30 * time.Second
	if snap.timeoutSec > 0 {
		timeout = time.Duration(snap.timeoutSec) * time.Second
	}
	ctx, cancel := context.WithTimeout(b.ctx, timeout)
	ctx = httpsvc.WithTransfer(ctx, httpsvc.Transfer{Files: snap.files, DownloadPath: snap.download, Progress: func(direction string, n, total int64) {
		d.postToUI(func() {
			a := &d.app.api
			if a.activeSendID != sendID || !a.pending || a.sendRunID != a.runID || a.sendViewID != a.viewID {
				return
			}
			label := "上传"
			if direction == "download" {
				label = "下载"
			}
			if total > 0 {
				label += fmt.Sprintf(" %d%%", n*100/total)
			} else {
				label += fmt.Sprintf(" %d KB", n/1024)
			}
			a.transferStatus = label
			d.invalidate()
		})
	}})
	b.mu.Lock()
	b.runs[sendID] = cancel
	b.mu.Unlock()
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		started := time.Now()

		// D60：后台解析认证秘密与受保护变量值（每次现场解密，不缓存明文）。
		var frozen apicfg.FrozenRequest
		var ferr error
		if refs := apicfg.SecretVariableRefs(env); len(refs) > 0 || len(runtimeValues) > 0 {
			if resolver == nil && len(refs) > 0 {
				d.finishLiveSend(sendID, b, "", nil, core.NewError(core.ErrState, "api.resolve", "凭据服务不可用", nil), started, frozen)
				return
			}
			values := runtimeValues
			for _, ref := range refs {
				s, rerr := resolver.Resolve(ctx, ref.CredentialRef)
				if rerr != nil {
					d.finishLiveSend(sendID, b, "", nil, rerr, started, frozen)
					return
				}
				if value := s[ref.Key]; value != "" {
					values[ref.Key] = value
				} else if value := s["value"]; value != "" {
					values[ref.Key] = value
				}
			}
			frozen, ferr = apicfg.FreezeRequestSecrets(req, env, values)
		} else {
			frozen, ferr = apicfg.FreezeRequest(req, env)
		}
		if ferr == nil {
			ctx, ferr = run.wrap(ctx, frozen.URL)
			if ferr == nil && validateAPIBody(snap.bodyType, frozen.Body) != nil {
				label := "JSON"
				if normalizeAPIBodyKind(snap.bodyType) == apiBodyXML {
					label = "XML"
				}
				ferr = fmt.Errorf("变量替换后 %s 格式无效", label)
			}
		}
		if ferr != nil {
			d.finishLiveSend(sendID, b, "", nil, ferr, started, frozen)
			return
		}
		var clientKeySecrets core.Secrets
		if frozen.ClientKeyPassRef != "" {
			if resolver == nil {
				d.finishLiveSend(sendID, b, "", nil, core.NewError(core.ErrState, "api.resolve", "凭据服务不可用", nil), started, frozen)
				return
			}
			kv, rerr := resolver.Resolve(ctx, frozen.ClientKeyPassRef)
			if rerr != nil {
				d.finishLiveSend(sendID, b, "", nil, rerr, started, frozen)
				return
			}
			pass := kv["clientKeyPassphrase"]
			if pass == "" {
				pass = kv["password"]
			}
			if pass == "" {
				pass = kv["value"]
			}
			if pass == "" {
				d.finishLiveSend(sendID, b, "", nil, core.NewError(core.ErrInvalid, "api.resolve", "私钥口令凭据缺少口令字段", nil), started, frozen)
				return
			}
			clientKeySecrets = core.Secrets{"clientKeyPassphrase": pass}
		}
		if isProtectedAuthStyle(string(req.AuthStyle)) {
			if resolver == nil {
				d.finishLiveSend(sendID, b, "", nil, core.NewError(core.ErrState, "api.resolve", "凭据服务不可用", nil), started, frozen)
				return
			}
			if len(clientKeySecrets) > 0 {
				authValues, rerr := (desktopAuthResolver{resolver, req.AuthStyle}).Resolve(ctx, req.CredentialRef)
				if rerr != nil {
					d.finishLiveSend(sendID, b, "", nil, rerr, started, frozen)
					return
				}
				merged := maps.Clone(authValues)
				if merged == nil {
					merged = core.Secrets{}
				}
				merged["clientKeyPassphrase"] = clientKeySecrets["clientKeyPassphrase"]
				id, resp, sendErr := b.service.Send(ctx, frozen, merged, 0)
				d.finishLiveSend(sendID, b, id, resp, sendErr, started, frozen)
				return
			}
			bridge := httpsvc.NewBridge(b.service, desktopAuthResolver{resolver, req.AuthStyle})
			id, resp, sendErr := bridge.SendProtected(ctx, "", frozen, req.CredentialRef, 0)
			d.finishLiveSend(sendID, b, id, resp, sendErr, started, frozen)
			return
		}
		id, resp, sendErr := b.service.Send(ctx, frozen, clientKeySecrets, 0)
		d.finishLiveSend(sendID, b, id, resp, sendErr, started, frozen)
	}()
	d.invalidate()
}

type desktopAuthResolver struct {
	core.CredentialResolver
	style apicfg.AuthStyle
}

func (r desktopAuthResolver) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	values, err := r.CredentialResolver.Resolve(ctx, ref)
	// The desktop previously saved Bearer tokens in the API-key field.
	if err == nil && r.style == apicfg.AuthBearer && strings.TrimSpace(values["password"]) == "" && values["apiKey"] != "" {
		values = maps.Clone(values)
		values["password"] = values["apiKey"]
	}
	return values, err
}

// finishLiveSend 统一收口：清除运行表、写审计、回投 UI 结果与终态归属。
func (d *nativeWindow) finishLiveSend(sendID int, b *apiLive, id core.RequestID, resp *httpsvc.Response, sendErr error, started time.Time, frozen apicfg.FrozenRequest) {
	b.mu.Lock()
	ended := time.Now()
	delete(b.runs, sendID)
	b.mu.Unlock()
	var record audit.Record
	var saved bool
	var auditErr error
	if frozen.URL != "" || sendErr != nil {
		if id == "" {
			id = core.NewRequestID()
		}
		record, saved, auditErr = b.recordAPIRequest(id, frozen, resp, sendErr, started)
	}
	// 阶段二·1：按冻结身份写脱敏历史（live 模式持久化）。
	var histEntry apiHistoryEntry
	var histOK bool
	if frozen.URL != "" {
		info := responseInfo{elapsed: time.Since(started)}
		errKind := ""
		if resp != nil {
			info.code = resp.StatusCode
			info.size = int(resp.BodyBytes)
			if resp.Elapsed > 0 {
				info.elapsed = resp.Elapsed
			}
		}
		if sendErr != nil {
			errKind = "failed"
		}
		history := frozen
		for _, source := range frozen.SecretSources {
			if source.Location == apicfg.LocURLPath || source.Location == apicfg.LocURLQuery {
				if u, e := url.Parse(frozen.URL); e == nil {
					history.URL = u.Scheme + "://" + u.Host + "/[redacted]"
				} else {
					history.URL = ""
				}
				break
			}
		}
		histEntry, histOK = b.recordPersistedHistory(history, info, errKind, started)
	}
	d.postToUI(func() {
		if saved {
			d.prependAuditHistory(auditHistoryEntry(record))
			if d.app.module == moduleAudit {
				d.invalidate()
			}
		}
		if auditErr != nil {
			d.setToast("写入 API 审计失败")
		}
		if histOK {
			d.app.api.appendHistoryEntry(histEntry)
		}
		if d.app.api.activeSendID == sendID {
			d.app.api.sendWindow = apiTimeWindow{started, ended}
		}
		d.onLiveAPIResult(sendID, resp, sendErr)
	})
}

// itoa 简易整数转字符串（避免额外依赖）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (d *nativeWindow) rejectAPISend(sendID int, message string) {
	a := &d.app.api
	b := d.live.api
	frozen := apicfg.FrozenRequest{Method: apicfg.RequestMethod(a.method)}
	err := core.NewError(core.ErrInvalid, "api.send", message, nil)
	started := time.Now()
	a.activeSendID, a.pending = 0, false
	a.acceptAPIResponse(&apiResponse{reqID: sendID, err: message, errKind: "invalid"})
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		d.finishLiveSend(sendID, b, "", nil, err, started, frozen)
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

// onLiveAPIResult applies a response only to the request view that started it.
func (d *nativeWindow) onLiveAPIResult(sendID int, resp *httpsvc.Response, err error) {
	a := &d.app.api
	if !apiLatestSendWins(a.activeSendID, sendID) || a.sendRunID != a.runID {
		return // 旧请求结果作废
	}
	a.pending = false
	a.activeSendID = 0
	if a.sendViewID != a.viewID {
		d.finishAPIBatch("请求已切换，批量停止")
		d.invalidate()
		return
	}
	out := &apiResponse{reqID: sendID}
	a.linkDiagnostics(out)
	if err != nil {
		var ce *core.Error
		out.err = err.Error()
		out.errKind = "failed"
		if errors.As(err, &ce) {
			out.err = ce.Message
			switch ce.Kind {
			case core.ErrCanceled:
				out.errKind = "canceled"
			case core.ErrTimeout:
				out.errKind = "timeout"
			case core.ErrTLS:
				out.errKind = "cert"
			case core.ErrAddress:
				out.errKind = "network"
			case core.ErrInvalid, core.ErrNotFound, core.ErrPermission:
				out.errKind = "invalid"
			}
		}
	} else if resp != nil {
		out.status = resp.StatusText
		out.code = resp.StatusCode
		out.body = resp.BodyPreview
		out.charset = resp.BodyCharset
		out.isBinary = resp.IsBinary
		out.contentType = resp.ContentType
		out.suggestedFilename = resp.SuggestedFilename
		if resp.IsBinary && !resp.Truncated && resp.BodyBytes <= 4<<20 {
			out.raw = append([]byte(nil), resp.BodyRaw...)
		}
		out.size = int(resp.BodyBytes)
		out.total = resp.TotalBytes
		out.truncate = resp.Truncated
		out.elapsed = resp.Elapsed
		out.tls = resp.RemoteTLS
		out.tlsInsecure = resp.TLSInsecure
		out.measure(resp)
		for _, h := range resp.Headers {
			out.headers = append(out.headers, apiHeader{key: h.Key, value: h.Value, secret: h.Secret})
		}
		for _, stage := range []struct {
			flag    uint32
			name    string
			elapsed time.Duration
		}{
			{httpsvc.StageDNSBit, "DNS", resp.StageDNS},
			{httpsvc.StageConnectBit, "TCP", resp.StageConnect},
			{httpsvc.StageTLSBit, "TLS", resp.StageTLS},
			{httpsvc.StageFirstByteBit, "首字节", resp.StageFirstByte},
		} {
			if resp.StagesCollected&stage.flag != 0 {
				out.phases = append(out.phases, phase{stage.name, int(stage.elapsed.Milliseconds())})
			}
		}
	}
	// 阶段三·3：用发送时冻结的断言快照评估（避免发送后编辑影响本次结果）。
	out.assertResults = evaluateAPIAsserts(a.sendAsserts, out)
	flow := a.flowRun
	a.flowRun = nil
	success := err == nil && apiBatchSuccess(out)
	if flow != nil {
		committed := flow.commit(a, out)
		if len(flow.rules) > 0 && !committed && success && flow.missing == "" {
			success = false
			out.assertResults = append(out.assertResults, apiAssertResult{Pass: false, Reason: "响应未满足提取条件"})
		}
		if flow.missing != "" && success {
			success = false
			out.assertResults = append(out.assertResults, apiAssertResult{Pass: false, Reason: "未提取到变量 " + flow.missing})
			d.setToast("提取失败：" + flow.missing)
		} else if committed && flow.download != "" {
			d.setToast("已下载到 " + flow.download)
		} else if committed && len(flow.values) > 0 {
			d.setToast("已提取 " + itoa(len(flow.values)) + " 个会话变量")
		}
	}
	a.acceptAPIResponse(out)
	if d.app.module == moduleAPI {
		d.invalidate()
	}
	// 集合顺序执行：一条终态后推进（成功=2xx/3xx，失败=其它或错误）。
	if a.batch.active {
		d.onAPIBatchResult(success)
	}
}

// recordAPIRequest writes on the worker even when the response view was closed.
func (b *apiLive) recordAPIRequest(id core.RequestID, frozen apicfg.FrozenRequest, resp *httpsvc.Response, err error, started time.Time) (audit.Record, bool, error) {
	if id == "" || b.audit == nil {
		return audit.Record{}, false, nil
	}
	ev := core.Event{Kind: core.EventHTTPRequest, ID: string(id), State: "succeeded"}
	if resp != nil {
		ev.Payload = resp
	}
	if err != nil {
		ev.State = "failed"
		var classified *core.Error
		if errors.As(err, &classified) {
			ev.Err = core.NewError(classified.Kind, "http.request", "", nil)
		}
		if core.IsKind(err, core.ErrCanceled) {
			ev.State = "canceled"
		}
	}
	var origin url.URL
	if target, parseErr := url.Parse(frozen.URL); parseErr == nil && target.Host != "" {
		origin = url.URL{Scheme: target.Scheme, Host: target.Host}
	}
	rec, ok := audit.RecordForHTTP(ev, origin.String(), started)
	if !ok {
		return audit.Record{}, false, nil
	}
	if origin.Host == "" {
		rec.Target = "请求地址未解析"
	}
	if frozen.Method != "" {
		rec.Target = string(frozen.Method) + " " + rec.Target
	}
	rec.Duration = time.Since(started)
	saved, writeErr := b.audit.RecordOnce(rec)
	return rec, saved, writeErr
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
