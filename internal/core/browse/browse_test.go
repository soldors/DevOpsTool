package browse

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// fakeReader 记录调用参数并按配置延迟/出错。
type fakeReader struct {
	mu     sync.Mutex
	delay  time.Duration
	err    error
	calls  []string
	totals map[string]int64
}

func (f *fakeReader) record(name string) func() {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
	return func() {}
}

func (f *fakeReader) wait(ctx context.Context) error {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return f.err
}

func pageWith(total int64, n int) core.Paging { return core.Paging{Total: total, Limit: n} }

func (f *fakeReader) Databases(ctx context.Context, _ core.Target, _ core.Secrets, p core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	f.record("databases")
	if err := f.wait(ctx); err != nil {
		return nil, core.Paging{}, err
	}
	return []core.DatabaseInfo{{Name: "demo"}}, pageWith(1, p.Limit), nil
}

func (f *fakeReader) Schemas(ctx context.Context, _ core.Target, _ core.Secrets, database string, p core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	f.record("schemas:" + database)
	if err := f.wait(ctx); err != nil {
		return nil, core.Paging{}, err
	}
	return []core.SchemaInfo{{Name: "public"}}, pageWith(3, p.Limit), nil
}

func (f *fakeReader) Relations(ctx context.Context, _ core.Target, _ core.Secrets, database, schema string, p core.Paging) ([]core.RelationInfo, core.Paging, error) {
	f.record("relations:" + database + "." + schema)
	if err := f.wait(ctx); err != nil {
		return nil, core.Paging{}, err
	}
	return []core.RelationInfo{{Name: "服务器清单", Schema: schema, Kind: core.RelationTable}}, pageWith(7, p.Limit), nil
}

func (f *fakeReader) Columns(ctx context.Context, _ core.Target, _ core.Secrets, database, schema, relation string, p core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	f.record("columns:" + schema + "." + relation)
	if err := f.wait(ctx); err != nil {
		return nil, core.Paging{}, err
	}
	return []core.ColumnInfo{{Name: "名称", TypeName: "text"}}, pageWith(2, p.Limit), nil
}

type okResolver struct{}

func (okResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{"password": "x"}, nil
}

type failingResolver struct{}

func (failingResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return nil, core.NewError(core.ErrNotFound, "cred", "凭据引用不存在", nil)
}

func fixture(t *testing.T) (*core.Dispatcher, *Service, *fakeReader) {
	t.Helper()
	events := core.NewDispatcher()
	reader := &fakeReader{}
	s := NewService(events, okResolver{})
	s.RegisterReader(core.DriverPostgres, reader)
	return events, s, reader
}

var testTarget = core.Target{
	AssetID: core.NewAssetID(), Driver: core.DriverPostgres,
	Host: "127.0.0.1", Port: 5432, Database: "demo",
	CredentialRef: "cred-1", ReadOnly: true,
}

func waitForTerminal(t *testing.T, got func() []core.Event, id string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range got() {
			if ev.ID == id && core.BrowseState(ev.State).Terminal() {
				return ev
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("浏览 %s 未在期限内到达终态: %+v", id, got())
	return core.Event{}
}

func TestReadyFlowAndPayload(t *testing.T) {
	events, s, _ := fixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}

	id, err := s.Start(context.Background(), testTarget, "sess-1", 1, BrowseRequest{Kind: KindRelations, Schema: "public", Page: core.Paging{Limit: 20}})
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
	if terminal.State != string(core.BrowseReady) {
		t.Fatalf("应 ready: %+v", terminal)
	}
	result, ok := terminal.Payload.(*BrowseResult)
	if !ok {
		t.Fatalf("载荷类型错误: %+v", terminal.Payload)
	}
	if result.Page.Total != 7 || len(result.Relations) != 1 || result.Relations[0].Name != "服务器清单" {
		t.Fatalf("分页与内容不符: %+v", result)
	}
	if len(result.Identities) != 1 || result.Identities[0].Key == "" || result.Identities[0].Schema != "public" || result.Identities[0].Relation != "服务器清单" {
		t.Fatalf("对象身份不符: %+v", result.Identities)
	}
	if terminal.Generation != 1 || terminal.SessionID != "sess-1" {
		t.Fatalf("代次/会话归属错误: %+v", terminal)
	}
	s.Close()
}

func TestGenerationSupersedesOldLoad(t *testing.T) {
	events, s, reader := fixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	reader.delay = 400 * time.Millisecond

	oldID, err := s.Start(context.Background(), testTarget, "sess-1", 1, BrowseRequest{Kind: KindSchemas})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // 旧代已进入读取
	newID, err := s.Start(context.Background(), testTarget, "sess-1", 2, BrowseRequest{Kind: KindSchemas})
	if err != nil {
		t.Fatal(err)
	}

	oldTerm := waitForTerminal(t, snapshot, string(oldID), 3*time.Second)
	if oldTerm.State != string(core.BrowseCanceled) {
		t.Fatalf("旧代应以取消收场: %+v", oldTerm)
	}
	if oldTerm.Payload != nil {
		t.Fatalf("旧代不应携带结果: %+v", oldTerm.Payload)
	}
	if oldTerm.Generation != 1 {
		t.Fatalf("旧代事件代次错误: %+v", oldTerm)
	}
	newTerm := waitForTerminal(t, snapshot, string(newID), 3*time.Second)
	if newTerm.State != string(core.BrowseReady) || newTerm.Payload == nil {
		t.Fatalf("新代应 ready 且带结果: %+v", newTerm)
	}
	s.Close()
}

func TestCancelLifecycle(t *testing.T) {
	events, s, reader := fixture(t)
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	reader.delay = 300 * time.Millisecond

	id, err := s.Start(context.Background(), testTarget, "sess-1", 1, BrowseRequest{Kind: KindDatabases})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	s.Cancel(id)
	term := waitForTerminal(t, func() []core.Event { return got }, string(id), 2*time.Second)
	if term.State != string(core.BrowseCanceled) {
		t.Fatalf("应取消: %+v", term)
	}
	s.Close()
}

func TestFailureCarriesClassifiedError(t *testing.T) {
	events, s, reader := fixture(t)
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	reader.err = core.NewError(core.ErrPermission, "pg", "权限不足", nil)

	id, err := s.Start(context.Background(), testTarget, "sess-1", 1, BrowseRequest{Kind: KindColumns, Schema: "public", Relation: "t"})
	if err != nil {
		t.Fatal(err)
	}
	term := waitForTerminal(t, func() []core.Event { return got }, string(id), 2*time.Second)
	if term.State != string(core.BrowseFailed) || term.Err == nil || term.Err.Kind != core.ErrPermission {
		t.Fatalf("失败应携带分类错误: %+v", term)
	}
	s.Close()
}

func TestResolverFailure(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, failingResolver{})
	s.RegisterReader(core.DriverPostgres, &fakeReader{})
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	id, err := s.Start(context.Background(), testTarget, "sess-1", 1, BrowseRequest{Kind: KindSchemas})
	if err != nil {
		t.Fatal(err)
	}
	term := waitForTerminal(t, func() []core.Event { return got }, string(id), 2*time.Second)
	if term.State != string(core.BrowseFailed) || term.Err.Kind != core.ErrNotFound {
		t.Fatalf("凭据缺失应失败: %+v", term)
	}
	s.Close()
}

func TestUnknownDriverAndKind(t *testing.T) {
	_, s, _ := fixture(t)
	// 未注册驱动。
	_, err := s.Start(context.Background(), core.Target{Driver: "mysql"}, "sess", 1, BrowseRequest{Kind: KindSchemas})
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未注册驱动应拒绝: %v", err)
	}
	// 未知层级在终态失败。
	events, s2, _ := fixture(t)
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	id, err := s2.Start(context.Background(), testTarget, "sess", 1, BrowseRequest{Kind: "bogus"})
	if err != nil {
		t.Fatal(err)
	}
	term := waitForTerminal(t, func() []core.Event { return got }, string(id), 2*time.Second)
	if term.State != string(core.BrowseFailed) {
		t.Fatalf("未知层级应失败: %+v", term)
	}
	s.Close()
	s2.Close()
}

func TestPagingPassthrough(t *testing.T) {
	events, s, _ := fixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	get := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
	req := BrowseRequest{Kind: KindSchemas, Database: "db-中文", Page: core.Paging{Offset: 5, Limit: 10}}
	id, err := s.Start(context.Background(), testTarget, "sess", 9, req)
	if err != nil {
		t.Fatal(err)
	}
	term := waitForTerminal(t, get, string(id), 2*time.Second)
	result := term.Payload.(*BrowseResult)
	if result.Request.Page.Offset != 5 || result.Request.Page.Limit != 10 || result.Page.Total != 3 {
		t.Fatalf("分页参数未回传: %+v", result)
	}
	if result.Request.Database != "db-中文" {
		t.Fatalf("库名未回传: %+v", result.Request)
	}
	s.Close()
}

func TestCloseWaitsForLoads(t *testing.T) {
	_, s, reader := fixture(t)
	reader.delay = 500 * time.Millisecond
	_, err := s.Start(context.Background(), testTarget, "sess", 1, BrowseRequest{Kind: KindSchemas})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close 未等待浏览退出")
	}
	_, err = s.Start(context.Background(), testTarget, "sess", 2, BrowseRequest{Kind: KindSchemas})
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝: %v", err)
	}
}

func TestIdentityKeysAreStableAndLengthSafe(t *testing.T) {
	req := BrowseRequest{Kind: KindRelations, Database: "db:中文", Schema: "a:b", Page: core.Paging{Limit: 1, Offset: 0}}
	first := &BrowseResult{Relations: []core.RelationInfo{{Schema: "a:b", Name: "c", Kind: core.RelationTable}}}
	second := &BrowseResult{Relations: []core.RelationInfo{{Schema: "a:b", Name: "c", Kind: core.RelationTable}}}
	a, b := resultIdentities(req, first, "ignored"), resultIdentities(req, second, "ignored")
	if len(a) != 1 || len(b) != 1 || a[0].Key != b[0].Key {
		t.Fatalf("分页身份不稳定: %+v / %+v", a, b)
	}
	ambiguous := &BrowseResult{Relations: []core.RelationInfo{{Schema: "a", Name: "b:c", Kind: core.RelationTable}}}
	if resultIdentities(req, ambiguous, "ignored")[0].Key == a[0].Key {
		t.Fatal("长度前缀未能区分边界不同的名称")
	}
	columnsReq := BrowseRequest{Kind: KindColumns, Database: "db", Schema: "s", Relation: "t"}
	columns := &BrowseResult{Columns: []core.ColumnInfo{
		{Schema: "s", Table: "t", Name: "dup", Position: 1},
		{Schema: "s", Table: "t", Name: "dup", Position: 2},
	}}
	ids := resultIdentities(columnsReq, columns, "ignored")
	if len(ids) != 2 || ids[0].Key == ids[1].Key {
		t.Fatalf("重名列身份未按 ordinal 区分: %+v", ids)
	}
}
