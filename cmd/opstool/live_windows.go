package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/audit"
	"opstool/internal/core/browse"
	"opstool/internal/core/connect"
	"opstool/internal/core/credentials"
	coreexec "opstool/internal/core/exec"
	"opstool/internal/core/export"
)

type liveWorkbench struct {
	ctx         context.Context
	cancel      context.CancelFunc
	unsubscribe func()
	assets      *assets.Store
	creds       *credentials.Store
	connections *connect.Service
	catalog     *browse.Service
	queries     *coreexec.Service
	exports     *export.Service
	history     *audit.Store
	records     *audit.Service
	api         *apiLive
	apiErr      error
	onEvent     func(core.Event)
	my          *mysql.Adapter
	ora         *oracle.Adapter
	ms          *mssql.Adapter
	pg          *postgres.Adapter
	writes      sync.WaitGroup
	procReaders map[core.Driver]browse.ProcCatalogReader
	procCache   *procCatalogCache
	explorers   map[core.Driver]browse.ExplorerCatalogReader
}

type testCredentialsKey struct{}
type testCredentialResolver struct{ store core.CredentialResolver }

func (r testCredentialResolver) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	if fields, ok := ctx.Value(testCredentialsKey{}).(core.Secrets); ok && ref == "connection-test" {
		return fields, nil
	}
	return r.store.Resolve(ctx, ref)
}

func openLiveWorkbench(dir string, onEvent func(core.Event)) (*liveWorkbench, error) {
	assetStore, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		return nil, err
	}
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		return nil, err
	}
	history, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := core.NewDispatcher()
	pg := postgres.New()
	pg.ReadOnlySession = true
	b := &liveWorkbench{
		ctx: ctx, cancel: cancel,
		assets: assetStore, creds: creds, history: history, records: audit.NewService(history), onEvent: onEvent,
		connections: connect.NewService(events, testCredentialResolver{store: creds}),
		catalog:     browse.NewService(events, creds), queries: coreexec.NewService(events, creds),
		exports: export.NewService(events),
	}
	ms := mssql.New()
	my := mysql.New()
	ora := oracle.New()
	b.my, b.ora, b.ms, b.pg = my, ora, ms, pg
	b.procReaders = map[core.Driver]browse.ProcCatalogReader{
		core.DriverMSSQL: ms, core.DriverPostgres: pg, core.DriverMySQL: my, core.DriverOracle: ora,
	}
	b.procCache = newProcCatalogCache()
	b.explorers = map[core.Driver]browse.ExplorerCatalogReader{
		core.DriverMSSQL: ms, core.DriverPostgres: pg, core.DriverMySQL: my, core.DriverOracle: ora,
	}
	for _, pair := range []struct {
		driver core.Driver
		dialer core.Dialer
		reader core.CatalogReader
	}{
		{core.DriverMSSQL, ms, ms},
		{core.DriverPostgres, pg, pg},
		{core.DriverMySQL, my, my},
		{core.DriverOracle, ora, ora},
	} {
		b.connections.RegisterDialer(pair.driver, pair.dialer)
		b.catalog.RegisterReader(pair.driver, pair.reader)
	}
	// Editor queries use the frozen target policy. Browsing and connection
	// checks retain their forced read-only adapter.
	b.queries.RegisterRunner(core.DriverPostgres, postgres.New())
	b.queries.RegisterRunner(core.DriverMSSQL, ms)
	b.queries.RegisterRunner(core.DriverMySQL, my)
	b.queries.RegisterRunner(core.DriverOracle, ora)
	apiBridge, apiErr := openAPILive(dir, events, b.records)
	if apiErr != nil {
		b.apiErr = apiErr
	} else {
		apiBridge.store.OmitLegacyExamples()
		b.api = apiBridge
	}
	b.unsubscribe = events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventRun && core.RunState(ev.State).Terminal() {
			b.recordRun(ev)
		}
		onEvent(ev)
	})
	return b, nil
}

func (b *liveWorkbench) close() {
	b.cancel()
	if b.api != nil {
		b.api.close()
	}
	b.connections.Close()
	b.catalog.Close()
	b.queries.Close()
	b.exports.Close()
	b.unsubscribe()
	b.writes.Wait()
	if b.my != nil {
		b.my.CloseAll()
	}
	if b.ora != nil {
		b.ora.CloseAll()
	}
	if b.ms != nil {
		b.ms.Close()
	}
	if b.pg != nil {
		_ = b.pg.Close(context.Background())
	}
	b.history.Close()
}

func (b *liveWorkbench) evictConnectionPools(connID string) {
	if b == nil {
		return
	}
	if b.my != nil {
		b.my.Evict(connID)
	}
	if b.ora != nil {
		b.ora.Evict(connID)
	}
}

// closeLiveBoth 关闭 live 工作台与 SSH 桥（G-TC-M1：任务库写者锁必须
// 释放，重开可接管）。生产关闭与测试清理共用；两者幂等可安全重复调用。
func (d *nativeWindow) closeLiveBoth() {
	// P2-4：退出前取消 ZMODEM 传输并把会话日志 flush/close。
	d.sshZmodemCancelAll()
	d.sshStopAllRecordings()
	if d.sshLive != nil {
		d.sshLive.close()
		d.sshLive = nil
	}
	if d.live != nil {
		d.live.close()
	}
}

func (d *nativeWindow) initLive(dir string) error {
	d.liveDataDir = dir
	b, err := openLiveWorkbench(dir, func(ev core.Event) {
		d.postToUI(func() { d.onLiveEvent(ev) })
	})
	if err != nil {
		return err
	}
	d.live = b
	// 只加载最近 auditMemoryLimit 条常驻 UI 内存；完整历史仍保留在磁盘。
	records, _, err := b.history.QuerySnapshot(context.Background(), b.history.TakeSnapshot(),
		audit.Filter{NewestFirst: true}, audit.QueryPage{Limit: auditMemoryLimit})
	if err != nil {
		b.close()
		return err
	}
	d.app = newWorkbenchState()
	d.reloadLiveAssets()
	d.app.history = make([]historyEntry, 0, len(records))
	for _, rec := range records {
		d.app.history = append(d.app.history, auditHistoryEntry(rec))
	}
	if b.api != nil {
		b.api.loadIntoUI(&d.app.api)
	} else {
		d.app.api = apiState{liveMode: true, method: "GET", unavailable: b.apiErr.Error(), activeColl: -1, activeReq: -1, activeEnv: -1}
	}
	// D63：初始化真实 SSH/SFTP 桥，加载真实主机清单（用户动作才连接）。
	sl, serr := openSSHLive(d, dir, b.creds, b.records)
	if serr != nil {
		d.app.ssh.liveMode = true
		d.app.ssh.hosts = nil
		d.app.ssh.sessions = nil
		d.setToast("SSH 服务初始化失败：" + sshErrText(serr))
	} else {
		d.sshLive = sl
		d.app.ssh.liveMode = true
		d.initializeSSHHosts(dir)
		sl.startTunnels()
		if b.api != nil && b.api.service != nil {
			b.api.service.SetSSHTunnelDialer(sl.tunnels)
		}
	}
	return nil
}

func auditHistoryEntry(rec audit.Record) historyEntry {
	h := auditProjection(rec)
	h.fromAudit = true
	h.auditVersion = rec.Version
	if len(rec.Counts) > 0 {
		data, _ := json.Marshal(rec.Counts)
		h.countsJSON = string(data)
		h.countsSummary = auditCounts(rec.Counts)
	}
	return h
}
func auditProjection(rec audit.Record) historyEntry {
	state := runStatus(rec.State)
	if rec.Module == audit.ModuleSSH && rec.State == "closed" && (rec.ErrorKind == "" || rec.ErrorKind == core.ErrCanceled) {
		state = statusDone
	} else if rec.ErrorKind == core.ErrCanceled && state == statusFailed {
		state = statusCanceled
	}
	return historyEntry{
		id: rec.ID, refID: rec.RefID, corrID: rec.CorrID, assetID: string(rec.AssetID), source: rec.Source, env: rec.Environment,
		sqlPreview: rec.SQLPreview, errorKind: rec.ErrorKind, startedAt: rec.StartedAt, finishedAt: rec.FinishedAt, rawState: rec.State,

		time: auditClock(rec), title: rec.Action, target: rec.Target,
		module: strings.ToUpper(string(rec.Module)), status: state, elapsed: rec.Duration,
		rows: int(rec.Counts["rows"]), detail: rec.Message,
	}
}

func (d *nativeWindow) reloadLiveAssets() {
	for _, s := range d.app.sessions {
		d.clearExplorerSearch(s)
	}
	if d.emptyExplorer != nil {
		d.clearExplorerSearch(d.emptyExplorer)
	}
	d.dismissSQLCompletion()
	d.sqlCompletion.cache = nil
	records := d.live.assets.List()
	d.app.assets = make([]asset, 0, len(records))
	for _, rec := range records {
		env := envTest
		if rec.Environment == core.EnvProduction {
			env = envProd
		}
		label := "PostgreSQL"
		switch rec.Driver {
		case core.DriverMSSQL:
			label = "SQL Server"
		case core.DriverMySQL:
			label = "MySQL"
		case core.DriverOracle:
			label = "Oracle"
		}
		user := ""
		if d.live.creds != nil && rec.CredentialRef != "" {
			if fields, err := d.live.creds.Resolve(context.Background(), rec.CredentialRef); err == nil {
				user = fields["username"]
			}
		}
		d.app.assets = append(d.app.assets, asset{
			user: user, tlsMode: core.NormalTLSMode(rec.TLSMode), policy: savedAssetPolicy(rec.ReadOnly, rec.ReadOnlyLocked),
			id: string(rec.ID), name: rec.Name, env: env, driver: label, host: rec.Host,
			port: strconv.Itoa(rec.Port), db: rec.Database, kind: moduleSQL, readOnly: rec.ReadOnly,
			oracleMode: rec.OracleConnectMode, oracleRole: rec.OracleRole,
		})
	}
	// 连接地址/驱动/凭据等身份变化后，旧健康状态立即失效。
	d.invalidateStaleConnectionHealth()
	// 连接改名/改地址/删除后，状态栏按最新连接记录重算。
	d.refreshConnectionStatusBar()
	if d.app.module == moduleAssets {
		d.refreshAssetsFromModules()
	}
}

func (d *nativeWindow) liveSQLTarget(s *session) (core.Target, bool) {
	if d.live == nil || d.live.assets == nil {
		return core.Target{}, false
	}
	rec, ok := d.live.assets.Get(core.AssetID(s.assetID))
	if !ok {
		return core.Target{}, false
	}
	target := rec.Target()
	target.ReadOnly = rec.ReadOnlyLocked || d.executionTargetReadOnly(s, rec.ReadOnly)
	if s.queryDatabase != "" {
		target.Database = s.queryDatabase
	}
	target.Schema = s.ctxSchema
	return target, true
}

func (d *nativeWindow) submitLiveQuery(s *session, sql string) bool {
	return d.submitLiveSQL(s, sql, nil, nil)
}

func (d *nativeWindow) submitLiveProcedure(s *session, sql string, procedure *browse.ProcedureAction) {
	d.submitLiveSQL(s, sql, procedure, nil)
}

func (d *nativeWindow) submitLiveSQL(s *session, sql string, procedure *browse.ProcedureAction, action *browse.ObjectAction) bool {
	if edit := s.gridEdit; edit != nil && (edit.committing || len(edit.changes) > 0) {
		d.setToast("请先提交或放弃表格修改，再执行新的查询")
		return false
	}
	target, ok := d.liveSQLTarget(s)
	if !ok {
		d.clearExecutionRange(s)
		d.setToast("请先选择已保存的数据库连接")
		return false
	}
	identity := d.connectionIdentity(s.assetID)
	req := d.liveQueryRequest(s, target, sql)
	req.Procedure, req.ObjectAction = procedure, action
	id, err := d.live.queries.Start(d.live.ctx, req)
	if err != nil {
		d.clearExecutionRange(s)
		d.setToast(err.Error())
		return false
	}
	d.app.tracer.beginLocalSQL(string(id), target, sql)
	s.runID, s.status, s.diagnostic = string(id), statusConnecting, nil
	s.planRunID = ""
	s.running = true
	d.clearResultSelection(s)
	d.memoryDropped(sqlDropSize(s.result), false)
	releaseResultSetRefs(s.result)
	s.result = nil
	s.gridEdit = nil
	s.runAssetIdentity = identity
	s.executedSQL = sql
	s.executedDB = target.Database
	s.executedSchema = target.Schema
	// 记录主源表（供结果集「安全更新当前行」定位）。
	s.safeTable, s.safeTableSchema, s.safeTableDB = mainTableTarget(sql, string(target.Driver), target.Database)
	d.app.runningSession = s.id
	if s.batchRun == nil || s.batchRun.idx == 1 {
		s.view.resultTab = resultTabResults
		d.revealResultPane(s)
	} else {
		d.syncResultPaneLayout(s)
	}
	d.invalidate()
	return true
}

func runStatus(state string) status {
	switch core.RunState(state) {
	case core.RunConnecting:
		return statusConnecting
	case core.RunRunning:
		return statusRunning
	case core.RunCancelRequested:
		return statusCanceling
	case core.RunSucceeded:
		return statusDone
	case core.RunCanceled:
		return statusCanceled
	case core.RunTimedOut:
		return statusTimeout
	default:
		return statusFailed
	}
}

func liveSnapshotPart(raw *core.ResultSnapshot) *resultSnapshot {
	out := &resultSnapshot{
		raw: raw, runID: string(raw.RunID), source: raw.Target.AssetName, assetID: string(raw.Target.AssetID),
		eivedRows: raw.ReadRows, elapsed: raw.Elapsed, truncated: raw.Truncated,
		completedAt: raw.CompletedAt, status: statusDone, message: raw.Notice,
		columns:        make([]column, len(raw.Columns)),
		serverMessages: append([]string(nil), raw.Messages...),
	}
	for i, c := range raw.Columns {
		out.columns[i] = column{key: strconv.Itoa(i), label: c.Name, typ: colText}
		switch c.TypeName {
		case "int2", "int4", "int8", "float4", "float8", "numeric", "oid":
			out.columns[i].typ = colNumber
		}
	}
	return out
}

func liveSnapshot(raw *core.ResultSnapshot) *resultSnapshot {
	out := liveSnapshotPart(raw)
	if len(raw.AdditionalSets) > 0 {
		out.sets = make([]*resultSnapshot, 1, 1+len(raw.AdditionalSets))
		out.sets[0] = out
		for i := range raw.AdditionalSets {
			set := raw.AdditionalSets[i]
			part := *raw
			part.Columns = set.Columns
			part.Rows = set.Rows
			part.ReadRows = set.ReadRows
			part.Truncated = set.Truncated
			part.Notice = set.Notice
			part.AdditionalSets = nil
			part.Messages = nil
			child := liveSnapshotPart(&part)
			child.serverMessages = out.serverMessages
			out.sets = append(out.sets, child)
		}
	}
	return out
}

// trimProbeRows 精确裁剪 maxRows+1 探测行，返回实际保留行数与是否发生截断。
// 纯函数，便于单测：即使驱动误带回 maxRows+1 行，也只保留前 maxRows 行。
func trimProbeRows(rows []cellRow, maxRows int) ([]cellRow, bool) {
	if maxRows <= 0 || len(rows) <= maxRows {
		return rows, false
	}
	return rows[:maxRows], true
}

// normalizeResultLimit 守住 maxRows：即使驱动误带回 maxRows+1 探测行，也只保留前 M 行，
// 并保证 truncated 时展示行数严格等于 maxRows（绝不显示 3601）。
func normalizeResultLimit(res *resultSnapshot, maxRows int) {
	if res == nil || maxRows <= 0 {
		return
	}
	if len(res.sets) > 0 {
		for _, set := range res.sets {
			normalizeResultSetLimit(set, maxRows)
		}
		return
	}
	normalizeResultSetLimit(res, maxRows)
}

func normalizeResultSetLimit(res *resultSnapshot, maxRows int) {
	if res == nil || maxRows <= 0 {
		return
	}
	if res.rowCount() > maxRows {
		res.revision++
		res.truncated = true
	}
	if trimmed, cut := trimProbeRows(res.rows, maxRows); cut {
		res.rows = trimmed
		if len(res.nulls) > maxRows {
			res.nulls = res.nulls[:maxRows]
		}
		res.truncated = true
	}
	if res.truncated {
		// 截断态：展示行数、已读行数一律钳到 maxRows。
		if res.eivedRows > maxRows {
			res.eivedRows = maxRows
		}
		if len(res.rows) > maxRows {
			res.rows = res.rows[:maxRows]
		}
		if res.raw != nil {
			if len(res.raw.Rows) > maxRows {
				clear(res.raw.Rows[maxRows:])
				res.raw.Rows = res.raw.Rows[:maxRows]
			}
			if res.raw.ReadRows > maxRows {
				res.raw.ReadRows = maxRows
			}
			res.raw.Truncated = true
		}
	}
	if res.rowCount() > 0 {
		res.eivedRows = res.rowCount()
	} else if maxRows >= 0 && res.truncated {
		res.eivedRows = 0
	}
}

// Drivers scrub known secrets. Mask labelled credentials before local display and history.
var liveSecretField = regexp.MustCompile(`(?i)\b(password|pwd|access_token|token|api[_-]?key|secret|authorization)["']?\s*[:=]\s*(?:bearer\s+|basic\s+)?(?:"[^"]*"|'[^']*'|[^\s,;&]+)`)
var liveURLPassword = regexp.MustCompile(`(://[^/\s:@]+:)[^@\s]+@`)

func liveRunErrorMessage(err *core.Error, diag *coreexec.Diagnostic) string {
	var msg string
	if err != nil {
		if errors.Is(err, core.ErrReadOnlyProtection) {
			return "应用只读保护已拦截本次操作"
		}
		msg = strings.TrimSpace(core.Scrub(err.Message))
	}
	if msg == "" && diag != nil {
		msg = strings.TrimSpace(core.Scrub(diag.Message))
	}
	if msg == "" && err != nil {
		return "SQL 执行失败"
	}
	msg = liveSecretField.ReplaceAllString(msg, "$1="+core.Redact())
	return liveURLPassword.ReplaceAllString(msg, "$1"+core.Redact()+"@")
}

func (d *nativeWindow) onLiveEvent(ev core.Event) {
	switch ev.Kind {
	case core.EventRun:
		sessionID, err := strconv.Atoi(string(ev.SessionID))
		if err != nil {
			return
		}
		e := runEvent{sessionID: sessionID, runID: ev.ID, kind: evtStatus, status: runStatus(ev.State)}
		e.diagnostic, _ = ev.Payload.(*coreexec.Diagnostic)
		if core.RunState(ev.State).Terminal() {
			e.kind = evtResult
			owner := d.sessionByID(sessionID)

			if data, ok := ev.Payload.(*coreexec.Result); ok && data.Snapshot != nil {
				e.result = liveSnapshot(data.Snapshot)
				limit := d.app.settings.MaxRows
				if owner != nil && owner.editTable != nil {
					limit = d.editTableRowLimit(owner)
				}
				normalizeResultLimit(e.result, limit)
				e.diagnostic = data.Diagnostic
			}
		}
		if ev.Err != nil || (e.kind == evtResult && e.status != statusDone) {
			e.message = liveRunErrorMessage(ev.Err, e.diagnostic)
		}
		if e.kind == evtResult {
			d.app.tracer.finishLocalSQL(ev, e)
		}
		if d.live != nil && d.live.assets != nil && ev.Target != nil && core.RunState(ev.State) == core.RunSucceeded {
			id := string(ev.Target.AssetID)
			identity := targetIdentity(*ev.Target)
			if owner := d.sessionByID(sessionID); owner != nil && owner.runID == ev.ID && owner.runAssetIdentity != "" {
				identity = owner.runAssetIdentity
			}
			if until := d.disconnectedAt[id]; until.IsZero() || ev.StartedAt.After(until) {
				d.markAssetHealth(id, identity, true)
			}
		}
		d.onRunEvent(e)
	case core.EventConnectTest:
		d.onLiveConnectionTest(ev)
	case core.EventBrowse:
		d.onLiveBrowse(ev)
	case core.EventAudit:
		if rec, ok := ev.Payload.(audit.Record); ok {
			for _, h := range d.app.history {
				if rec.ID != "" && h.id == rec.ID {
					return
				}
			}
			d.prependAuditHistory(auditHistoryEntry(rec))
			d.invalidate()
		}
		if ev.Err != nil {
			d.setToast(ev.Err.Message)
		}
	case core.EventExport:
		d.onExportEvent(ev)
	}
}

func (b *liveWorkbench) recordRun(ev core.Event) {
	if ev.Target == nil {
		return
	}
	target := ev.Target
	record, ok := audit.RecordForRun(ev, target.AssetName, "", ev.StartedAt)
	if !ok {
		return
	}
	record.AssetID, record.Environment = target.AssetID, target.Environment
	// SQL 文本和服务端异常可能含业务数据。历史只留分类和任务状态。
	record.Message = ""
	b.writes.Add(1)
	go func() {
		defer b.writes.Done()
		if saved, err := b.records.RecordOnce(record); err != nil {
			b.onEvent(core.Event{Kind: core.EventAudit, ID: ev.ID,
				Err: core.NewError(core.ErrStorage, "audit.record", "写入本地历史失败", nil)})
		} else if saved && b.onEvent != nil {
			b.onEvent(core.Event{Kind: core.EventAudit, ID: ev.ID, Payload: record})
		}
	}()
}

// liveQueryRequest 构造提交给执行服务的请求（超时语义的唯一真源）。
//
// 「不限」以 NoTimeout=true 表达（Timeout 为 0），其余按设置秒数
// （未设置回落 30s）。用户点「停止」在任何模式下都可取消。
func (d *nativeWindow) liveQueryRequest(s *session, target core.Target, sql string) coreexec.Request {
	unlimited := d.queryTimeoutUnlimited()
	timeout := time.Duration(0)
	if !unlimited {
		timeout = time.Duration(d.settingsTimeoutSeconds()) * time.Second
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
	}
	sessionID := core.SessionID("")
	if s != nil {
		sessionID = core.SessionID(strconv.Itoa(s.id))
	}
	return coreexec.Request{
		SessionID: sessionID, Target: target, SQL: sql,
		Timeout: timeout, NoTimeout: unlimited,
		Preview: d.app.settings.MaxRows,
	}
}
