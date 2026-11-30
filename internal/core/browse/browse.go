// Package browse 实现对象树浏览服务（G06 编排层）。
//
// 契约：
//   - 每次浏览请求独立归属 BrowseID、SessionID 与加载代次（Generation）。
//   - 同一会话发起新一代浏览时取消旧代加载；旧代结果不得以新代身份发布。
//   - 事件序列 loading → ready/failed/canceled；失败携带分类错误。
//   - 分页参数原样传递给驱动，Total 回填。
package browse

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

// BrowseKind 标识浏览的层级。
type BrowseKind string

const (
	KindDatabases  BrowseKind = "databases"
	KindSchemas    BrowseKind = "schemas"
	KindRelations  BrowseKind = "relations"
	KindColumns    BrowseKind = "columns"
	KindExplorer   BrowseKind = "explorer"
	KindCompletion BrowseKind = "completion"
)

// BrowseRequest 描述一次对象浏览。
type BrowseRequest struct {
	Kind       BrowseKind         `json:"kind"`
	Database   string             `json:"database,omitempty"`
	Schema     string             `json:"schema,omitempty"`
	Relation   string             `json:"relation,omitempty"`
	Page       core.Paging        `json:"page"`
	Explorer   *ExplorerRequest   `json:"explorer,omitempty"`
	Completion *CompletionRequest `json:"completion,omitempty"`
}

// ObjectIdentity 是消费端可稳定引用的资产内目录对象键。
type ObjectIdentity struct {
	Key      string     `json:"key"`
	Kind     BrowseKind `json:"kind"`
	Database string     `json:"database,omitempty"`
	Schema   string     `json:"schema,omitempty"`
	Relation string     `json:"relation,omitempty"`
	Name     string     `json:"name,omitempty"`
	Position int        `json:"position,omitempty"`
}

// BrowseResult 是一次浏览的完整结果（不可变）。
type BrowseResult struct {
	BrowseID    core.BrowseID            `json:"browseId,omitempty"`
	SessionID   core.SessionID           `json:"sessionId,omitempty"`
	Generation  uint64                   `json:"generation,omitempty"`
	Target      core.Target              `json:"target"`
	Kind        BrowseKind               `json:"kind"`
	Request     BrowseRequest            `json:"request"`
	Databases   []core.DatabaseInfo      `json:"databases,omitempty"`
	Schemas     []core.SchemaInfo        `json:"schemas,omitempty"`
	Relations   []core.RelationInfo      `json:"relations,omitempty"`
	Columns     []core.ColumnInfo        `json:"columns,omitempty"`
	Identities  []ObjectIdentity         `json:"identities,omitempty"`
	Page        core.Paging              `json:"page"`
	Entries     []ExplorerEntry          `json:"entries,omitempty"`
	Suggestions []sqltext.CompletionItem `json:"suggestions,omitempty"`
}

type browseOwnership struct {
	assetID       core.AssetID
	driver        core.Driver
	host          string
	port          int
	tlsMode       string
	connectUser   string
	credentialRef core.CredentialRef
}

type browseScope struct {
	sessionID    core.SessionID
	ownership    browseOwnership
	kind         BrowseKind
	database     string
	allDatabases bool
	schema       string
	relation     string
	objectKind   ObjectKind
	objectOID    uint32
	explorer     ExplorerRequest
	completion   CompletionRequest
}

type browseLoad struct {
	id         core.BrowseID
	sessionID  core.SessionID
	generation uint64
	scope      browseScope
	target     core.Target
	cancel     context.CancelFunc
	canceled   bool
	terminal   bool
	columnRef  *ObjectRef
}

// Service 编排对象树浏览任务。
type Service struct {
	events   *core.Dispatcher
	resolver core.CredentialResolver

	mu          sync.Mutex
	frags       map[core.Driver]core.CatalogReader
	loads       map[core.BrowseID]*browseLoad
	latest      map[browseScope]core.BrowseID
	generations map[core.SessionID]uint64
	slots       chan struct{}
	wg          sync.WaitGroup
	closed      bool
}

const DefaultBrowseConcurrency = 8

func NewService(events *core.Dispatcher, resolver core.CredentialResolver) *Service {
	return NewServiceWithLimit(events, resolver, DefaultBrowseConcurrency)
}

func NewServiceWithLimit(events *core.Dispatcher, resolver core.CredentialResolver, limit int) *Service {
	if limit <= 0 {
		limit = DefaultBrowseConcurrency
	}
	return &Service{
		events:      events,
		resolver:    resolver,
		frags:       make(map[core.Driver]core.CatalogReader),
		loads:       make(map[core.BrowseID]*browseLoad),
		latest:      make(map[browseScope]core.BrowseID),
		generations: make(map[core.SessionID]uint64),
		slots:       make(chan struct{}, limit),
	}
}

// RegisterReader 注册驱动目录读取器。
func (s *Service) RegisterReader(driver core.Driver, r core.CatalogReader) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frags[driver] = r
}

func browseOwnershipFor(target core.Target) browseOwnership {
	return browseOwnership{
		assetID: target.AssetID, driver: target.Driver, host: target.Host, port: target.Port,
		tlsMode: core.NormalTLSMode(target.TLSMode), connectUser: target.ConnectUser, credentialRef: target.CredentialRef,
	}
}

func (s *Service) cancelOwnershipChangesLocked(sessionID core.SessionID, target core.Target) {
	ownership := browseOwnershipFor(target)
	for _, load := range s.loads {
		if load.sessionID == sessionID && load.scope.ownership.assetID == ownership.assetID &&
			load.scope.ownership.driver == ownership.driver && load.scope.ownership != ownership {
			load.canceled = true
			load.cancel()
		}
	}
}

func (s *Service) cancelCompletionDatabaseChangesLocked(sessionID core.SessionID, target core.Target, database string) {
	ownership := browseOwnershipFor(target)
	for _, load := range s.loads {
		if load.sessionID == sessionID && load.scope.kind == KindCompletion &&
			load.scope.ownership == ownership && load.scope.database != database {
			load.canceled = true
			load.cancel()
		}
	}
}

func browseScopeFor(target core.Target, sessionID core.SessionID, req BrowseRequest) browseScope {
	database := req.Database
	if database == "" {
		database = target.Database
	}
	allDatabases := false
	switch req.Kind {
	case KindDatabases:
		database = ""
	case KindCompletion:
		database = target.Database
	case KindExplorer:
		database = target.Database
		if req.Explorer != nil {
			switch req.Explorer.Kind {
			case ExplorerDatabase:
				database = ""
			case ExplorerSearch:
				if requested := strings.TrimSpace(req.Explorer.Parent.Database); requested == "" {
					database, allDatabases = "", true
				} else {
					database = requested
				}
			default:
				if requested := strings.TrimSpace(req.Explorer.Parent.Database); requested != "" {
					database = requested
				}
			}
		}
	}
	scope := browseScope{
		sessionID: sessionID, ownership: browseOwnershipFor(target),
		kind: req.Kind, database: database, allDatabases: allDatabases, schema: req.Schema, relation: req.Relation,
	}
	if req.Explorer != nil {
		scope.explorer = *req.Explorer
	}
	if req.Completion != nil {
		scope.completion = *req.Completion
	}
	return scope
}

func columnBrowseScope(target core.Target, sessionID core.SessionID, ref ObjectRef) browseScope {
	return browseScope{sessionID: sessionID, ownership: browseOwnershipFor(target), kind: KindColumns, database: ref.Database, schema: ref.Schema, relation: ref.Relation, objectKind: ref.Kind, objectOID: ref.OID}
}

// Start 发起浏览。同一 SessionID 的新一代请求会取消旧代加载。
func (s *Service) Start(parent context.Context, target core.Target, sessionID core.SessionID, generation uint64, req BrowseRequest) (core.BrowseID, error) {
	if req.Explorer != nil {
		explorer := *req.Explorer
		req.Explorer = &explorer
	}
	if req.Completion != nil {
		completion := *req.Completion
		req.Completion = &completion
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "browse.start", "服务已关闭", nil)
	}
	reader, ok := s.frags[target.Driver]
	if !ok {
		s.mu.Unlock()
		return "", core.NewError(core.ErrInvalid, "browse.start", "该驱动的对象浏览不可用", nil)
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		if errors.Is(err, context.Canceled) {
			return "", core.NewError(core.ErrCanceled, "browse.start", "浏览已取消", err)
		}
		return "", core.NewError(core.ErrTimeout, "browse.start", "浏览超时", err)
	}
	scope := browseScopeFor(target, sessionID, req)
	if current, ok := s.generations[sessionID]; ok && generation < current {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "browse.start", "浏览代次已过期", nil)
	}
	if generation > s.generations[sessionID] {
		for _, load := range s.loads {
			if load.sessionID == sessionID && load.generation != generation {
				load.canceled = true
				load.cancel()
			}
		}
		s.generations[sessionID] = generation
	}
	s.cancelOwnershipChangesLocked(sessionID, target)
	if req.Kind == KindCompletion {
		s.cancelCompletionDatabaseChangesLocked(sessionID, target, scope.database)
		for _, load := range s.loads {
			if load.sessionID == sessionID && load.scope.kind == KindCompletion && load.scope.ownership.assetID != target.AssetID {
				load.canceled = true
				load.cancel()
			}
		}
	}
	if oldID, ok := s.latest[scope]; ok {
		if old, exists := s.loads[oldID]; exists {
			old.canceled = true
			old.cancel()
		}
	}
	id := core.NewBrowseID()
	ctx, cancel := context.WithCancel(parent)
	load := &browseLoad{id: id, sessionID: sessionID, generation: generation, scope: scope, target: target, cancel: cancel}
	s.loads[id] = load
	s.latest[scope] = id
	s.wg.Add(1)
	s.mu.Unlock()

	go s.run(ctx, id, load, target, req, reader)
	return id, nil
}

// StartColumns 读取显式对象引用的列详情；所有事件回显同一引用。
func (s *Service) StartColumns(parent context.Context, target core.Target, sessionID core.SessionID, generation uint64, ref ObjectRef, page core.Paging) (core.BrowseID, error) {
	if err := ref.Validate(); err != nil {
		return "", err
	}
	if ref.AssetID != target.AssetID || ref.Driver != target.Driver {
		return "", core.NewError(core.ErrInvalid, "browse.columns", "对象引用与目标不一致", nil)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "browse.columns", "服务已关闭", nil)
	}
	reader, ok := s.frags[target.Driver]
	if !ok {
		s.mu.Unlock()
		return "", core.NewError(core.ErrInvalid, "browse.columns", "该驱动的对象浏览不可用", nil)
	}
	columnReader, ok := reader.(ColumnCatalogReader)
	if !ok {
		s.mu.Unlock()
		return "", core.NewError(core.ErrInvalid, "browse.columns", "该驱动不支持列详情", nil)
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		if errors.Is(err, context.Canceled) {
			return "", core.NewError(core.ErrCanceled, "browse.columns", "浏览已取消", err)
		}
		return "", core.NewError(core.ErrTimeout, "browse.columns", "浏览超时", err)
	}
	scope := columnBrowseScope(target, sessionID, ref)
	if current, exists := s.generations[sessionID]; exists && generation < current {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "browse.columns", "浏览代次已过期", nil)
	}
	if generation > s.generations[sessionID] {
		for _, load := range s.loads {
			if load.sessionID == sessionID && load.generation != generation {
				load.canceled = true
				load.cancel()
			}
		}
		s.generations[sessionID] = generation
	}
	s.cancelOwnershipChangesLocked(sessionID, target)
	if oldID, exists := s.latest[scope]; exists {
		if old, found := s.loads[oldID]; found {
			old.canceled = true
			old.cancel()
		}
	}
	id := core.NewBrowseID()
	ctx, cancel := context.WithCancel(parent)
	refCopy := ref
	load := &browseLoad{id: id, sessionID: sessionID, generation: generation, scope: scope, target: target, cancel: cancel, columnRef: &refCopy}
	s.loads[id] = load
	s.latest[scope] = id
	s.wg.Add(1)
	s.mu.Unlock()
	go s.runColumns(ctx, id, load, target, ref, page, columnReader)
	return id, nil
}

// Cancel 取消一次浏览。
func (s *Service) Cancel(id core.BrowseID) {
	s.mu.Lock()
	load, ok := s.loads[id]
	if ok {
		load.canceled = true
		load.cancel()
	}
	s.mu.Unlock()
}

// CancelSession 取消一个会话的全部目录层，不影响其他会话。
func (s *Service) CancelSession(sessionID core.SessionID) {
	s.mu.Lock()
	for _, load := range s.loads {
		if load.sessionID == sessionID {
			load.canceled = true
			load.cancel()
		}
	}
	s.mu.Unlock()
}

// Invalidate 取消一个资产当前仍在途的浏览与补全；database 为空表示该资产的全部数据库。
// 对跨库搜索，任一数据库失效都会取消其全部在途读取。它不缓存结果，也不自动提高 generation。
func (s *Service) Invalidate(sessionID core.SessionID, target core.Target, database string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	canceled := 0
	for _, load := range s.loads {
		if load.terminal || load.scope.ownership.assetID != target.AssetID || load.scope.ownership.driver != target.Driver {
			continue
		}
		if sessionID != "" && load.sessionID != sessionID {
			continue
		}
		if database != "" && load.scope.database != database && !load.scope.allDatabases {
			continue
		}
		load.canceled = true
		load.cancel()
		canceled++
	}
	return canceled
}

// Close 取消全部浏览并等待退出。
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, load := range s.loads {
		load.canceled = true
		load.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Service) acquire(ctx context.Context) error {
	select {
	case s.slots <- struct{}{}:
		if err := ctx.Err(); err != nil {
			s.release()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) release() {
	<-s.slots
}

func (s *Service) run(ctx context.Context, id core.BrowseID, load *browseLoad, target core.Target, req BrowseRequest, reader core.CatalogReader) {
	defer s.wg.Done()
	defer load.cancel()
	defer func() {
		s.mu.Lock()
		delete(s.loads, id)
		if s.latest[load.scope] == id {
			delete(s.latest, load.scope)
		}
		s.mu.Unlock()
	}()
	s.publish(load, id, core.BrowseLoading, nil, nil)
	if err := s.acquire(ctx); err != nil {
		s.finish(load, id, nil, err, nil)
		return
	}
	defer s.release()

	var result *BrowseResult
	secrets, err := s.resolver.Resolve(ctx, target.CredentialRef)
	if err == nil {
		result = &BrowseResult{BrowseID: id, SessionID: load.sessionID, Generation: load.generation, Target: target, Kind: req.Kind, Request: req, Page: req.Page}
		switch req.Kind {
		case KindDatabases:
			result.Databases, result.Page, err = reader.Databases(ctx, target, secrets, req.Page)
		case KindSchemas:
			result.Schemas, result.Page, err = reader.Schemas(ctx, target, secrets, req.Database, req.Page)
		case KindRelations:
			result.Relations, result.Page, err = reader.Relations(ctx, target, secrets, req.Database, req.Schema, req.Page)
		case KindColumns:
			result.Columns, result.Page, err = reader.Columns(ctx, target, secrets, req.Database, req.Schema, req.Relation, req.Page)
		case KindExplorer:
			explorer, ok := reader.(ExplorerCatalogReader)
			if !ok || req.Explorer == nil {
				err = core.NewError(core.ErrInvalid, "browse.explorer", "该驱动不支持对象资源浏览", nil)
				break
			}
			result.Entries, result.Page, err = explorer.Explore(ctx, target, secrets, *req.Explorer, req.Page)
		case KindCompletion:
			completion, ok := reader.(CompletionCatalogReader)
			if !ok || req.Completion == nil {
				err = core.NewError(core.ErrInvalid, "browse.completion", "该驱动不支持补全目录", nil)
				break
			}
			result.Suggestions, err = completion.Complete(ctx, target, secrets, *req.Completion)
		default:
			err = core.NewError(core.ErrInvalid, "browse.start", "未知浏览层级", nil)
		}
		if err == nil {
			result.Identities = resultIdentities(req, result, target)
		}
	}
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	s.finish(load, id, result, err, secrets)
}

func (s *Service) runColumns(ctx context.Context, id core.BrowseID, load *browseLoad, target core.Target, ref ObjectRef, page core.Paging, reader ColumnCatalogReader) {
	defer s.wg.Done()
	defer load.cancel()
	defer func() {
		s.mu.Lock()
		delete(s.loads, id)
		if s.latest[load.scope] == id {
			delete(s.latest, load.scope)
		}
		s.mu.Unlock()
	}()
	s.publishColumns(load, id, core.BrowseLoading, ColumnPage{Object: ref, Page: page}, nil)
	if err := s.acquire(ctx); err != nil {
		s.finishColumns(load, id, ref, page, ColumnPage{}, err, nil)
		return
	}
	defer s.release()
	var result ColumnPage
	secrets, err := s.resolver.Resolve(ctx, target.CredentialRef)
	if err == nil {
		result, err = reader.ColumnsForRef(ctx, target, secrets, ref, page)
		if err == nil && result.Object != ref {
			err = core.NewError(core.ErrState, "browse.columns", "列详情返回了其他对象引用", nil)
		}
	}
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	s.finishColumns(load, id, ref, page, result, err, secrets)
}

func (s *Service) finishColumns(load *browseLoad, id core.BrowseID, ref ObjectRef, page core.Paging, result ColumnPage, err error, secrets core.Secrets) {
	s.mu.Lock()
	if load.terminal {
		s.mu.Unlock()
		return
	}
	load.terminal = true
	superseded := s.generations[load.sessionID] != load.generation || s.latest[load.scope] != id
	canceled := load.canceled
	s.mu.Unlock()
	ce := wrapBrowse(err, secrets)
	state := core.BrowseReady
	if (superseded || canceled) && (ce == nil || ce.Kind != core.ErrCanceled) {
		ce = core.NewError(core.ErrCanceled, "browse.columns", "浏览已取消", nil)
	}
	if ce != nil {
		if ce.Kind == core.ErrCanceled || ce.Kind == core.ErrTimeout {
			state = core.BrowseCanceled
		} else {
			state = core.BrowseFailed
		}
		result = ColumnPage{}
	}
	if state != core.BrowseReady {
		result.Page = page
	}
	s.publishColumns(load, id, state, result, ce)
}

func (s *Service) publishColumns(load *browseLoad, id core.BrowseID, state core.BrowseState, page ColumnPage, err *core.Error) {
	page.Object = load.columnRefObject()
	page.BrowseID, page.SessionID, page.Generation, page.Target = id, load.sessionID, load.generation, load.target
	target := load.target
	s.events.Publish(core.Event{
		Kind: core.EventBrowse, ID: string(id), SessionID: load.sessionID,
		Generation: load.generation, Target: &target, State: string(state), Payload: &page, Err: err,
	})
}

func (load *browseLoad) columnRefObject() ObjectRef {
	if load.columnRef == nil {
		return ObjectRef{}
	}
	return *load.columnRef
}

func resultIdentities(req BrowseRequest, result *BrowseResult, target core.Target) []ObjectIdentity {
	database := req.Database
	if database == "" {
		database = target.Database
	}
	var out []ObjectIdentity
	switch req.Kind {
	case KindDatabases:
		for _, row := range result.Databases {
			out = append(out, ObjectIdentity{Key: identityKey(KindDatabases, string(target.AssetID), row.Name), Kind: KindDatabases, Database: row.Name, Name: row.Name})
		}
	case KindSchemas:
		for _, row := range result.Schemas {
			out = append(out, ObjectIdentity{Key: identityKey(KindSchemas, string(target.AssetID), database, row.Name), Kind: KindSchemas, Database: database, Schema: row.Name, Name: row.Name})
		}
	case KindRelations:
		for _, row := range result.Relations {
			out = append(out, ObjectIdentity{Key: identityKey(KindRelations, string(target.AssetID), database, row.Schema, row.Name, string(row.Kind)), Kind: KindRelations, Database: database, Schema: row.Schema, Relation: row.Name, Name: row.Name})
		}
	case KindColumns:
		for _, row := range result.Columns {
			out = append(out, ObjectIdentity{Key: identityKey(KindColumns, string(target.AssetID), database, row.Schema, row.Table, strconv.Itoa(row.Position)), Kind: KindColumns, Database: database, Schema: row.Schema, Relation: row.Table, Name: row.Name, Position: row.Position})
		}
	case KindExplorer:
		for _, row := range result.Entries {
			position := row.OID
			if row.Kind == ExplorerColumn {
				position = row.Ordinal
			}
			out = append(out, ObjectIdentity{Key: row.CatalogKey(target.AssetID), Kind: KindExplorer, Database: row.Database, Schema: row.Schema, Relation: row.Parent, Name: row.Name, Position: int(position)})
		}
	case KindCompletion:
		for _, item := range result.Suggestions {
			if item.Key == "" {
				continue
			}
			out = append(out, ObjectIdentity{Key: item.Key, Kind: KindCompletion, Database: item.Database, Schema: item.Schema, Relation: item.Table, Name: item.Name})
		}
	}
	return out
}

func identityKey(kind BrowseKind, parts ...string) string {
	var b strings.Builder
	b.WriteString(string(kind))
	for _, part := range parts {
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(len(part)))
		b.WriteByte(':')
		b.WriteString(part)
	}
	return b.String()
}

// finish 发布终态；被新一代取代的旧代只发布取消，不带结果，
// 保证旧数据不会进入新的浏览来源。
func (s *Service) finish(load *browseLoad, id core.BrowseID, result *BrowseResult, err error, secrets core.Secrets) {
	s.mu.Lock()
	if load.terminal {
		s.mu.Unlock()
		return
	}
	load.terminal = true
	superseded := s.generations[load.sessionID] != load.generation || s.latest[load.scope] != id
	canceled := load.canceled
	s.mu.Unlock()

	ce := wrapBrowse(err, secrets)
	state := core.BrowseReady
	payload := result
	if (superseded || canceled) && (ce == nil || ce.Kind != core.ErrCanceled) {
		ce = core.NewError(core.ErrCanceled, "browse.run", "浏览已取消", nil)
	}
	if ce != nil {
		switch ce.Kind {
		case core.ErrCanceled:
			state = core.BrowseCanceled
		case core.ErrTimeout:
			state = core.BrowseCanceled
		default:
			state = core.BrowseFailed
		}
		payload = nil
	}
	if superseded || canceled || state == core.BrowseCanceled {
		payload = nil
	}
	s.publish(load, id, state, payload, ce)
}

func (s *Service) publish(load *browseLoad, id core.BrowseID, state core.BrowseState, result *BrowseResult, err *core.Error) {
	target := load.target
	ev := core.Event{
		Kind:       core.EventBrowse,
		ID:         string(id),
		SessionID:  load.sessionID,
		Generation: load.generation,
		Target:     &target,
		State:      string(state),
		Err:        err,
	}
	if result != nil {
		ev.Payload = result
	}
	s.events.Publish(ev)
}

func wrapBrowse(err error, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	var ce *core.Error
	if errors.As(err, &ce) {
		return core.NewError(ce.Kind, ce.Op, core.Scrub(ce.Message, secrets), ce)
	}
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, "browse.run", "浏览已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, "browse.run", "浏览超时", err)
	}
	return core.NewError(core.ErrInternal, "browse.run", core.Scrub(err.Error(), secrets), err)
}
