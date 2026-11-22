package exec

import (
	"context"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// fakeRunner 模拟驱动：只读会话拒绝写语句，其他语句返回结果。
type fakeRunner struct {
	err           error
	sessReadOnly  bool // 模拟服务端只读会话
	delay         time.Duration
	lastSQL       string
	lastLimit     int
	lastCancelled bool
}

func (f *fakeRunner) RunQuery(ctx context.Context, t core.Target, _ core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	f.lastSQL, f.lastLimit = sql, limit
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			f.lastCancelled = true
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	// 简单模拟只读会话：写关键字被服务器拒绝。
	if f.sessReadOnly && isWriteKeyword(sql) {
		return nil, core.NewError(core.ErrPermission, "pg",
			"只读会话拒绝写入，操作被服务器回滚", nil)
	}
	rows := []core.Row{}
	if !strings.Contains(sql, "WHERE false") {
		rows = append(rows, core.Row{{Value: int64(1), Text: "1"}})
	}
	perm := core.PermissionReadWrite
	if f.sessReadOnly {
		perm = core.PermissionReadOnly
	}
	return &core.ResultSnapshot{
		Columns:     []core.Column{{Name: "one", TypeName: "int4"}},
		Rows:        rows,
		ReadRows:    len(rows),
		Permission:  perm,
		Elapsed:     2 * time.Millisecond,
		CompletedAt: time.Now(),
	}, nil
}

func isWriteKeyword(sql string) bool {
	head := strings.ToUpper(strings.TrimSpace(sql))
	for _, kw := range []string{"INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "ALTER", "TRUNCATE"} {
		if strings.HasPrefix(head, kw) {
			return true
		}
	}
	return false
}

type okResolver struct{}

func (okResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{"username": "reader", "password": "pw"}, nil
}

func fixture(t *testing.T) (*core.Dispatcher, *Service, *fakeRunner) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	r := &fakeRunner{}
	s.RegisterRunner(core.DriverPostgres, r)
	return events, s, r
}

func roTarget() core.Target {
	return core.Target{
		AssetID: core.NewAssetID(), AssetName: "只读测试库",
		Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "127.0.0.1", Port: 5432, Database: "demo",
		CredentialRef: "cred-1", ReadOnly: true,
	}
}

func request(sql string) Request {
	return Request{
		SessionID:  core.NewSessionID(),
		Generation: 1,
		Target:     roTarget(),
		SQL:        sql,
	}
}

func TestReadOnlySelectSucceeds(t *testing.T) {
	_, s, r := fixture(t)
	r.sessReadOnly = true
	res, err := s.Run(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatalf("只读查询失败: %v", err)
	}
	if res.Snapshot.Permission != core.PermissionReadOnly {
		t.Fatalf("应报告真实只读权限: %+v", res.Snapshot)
	}
	if len(res.Snapshot.Rows) != 1 {
		t.Fatalf("应返回 1 行: %+v", res.Snapshot.Rows)
	}
	if r.lastLimit != core.PreviewRowLimit {
		t.Fatalf("默认预览上限未传递: %d", r.lastLimit)
	}
}

func TestZeroRowsIsLegal(t *testing.T) {
	_, s, _ := fixture(t)
	res, err := s.Run(context.Background(), request("SELECT 1 WHERE false"))
	if err != nil {
		t.Fatalf("零行不应报错: %v", err)
	}
	if len(res.Snapshot.Rows) != 0 || res.Snapshot.ReadRows != 0 || res.Snapshot.Truncated {
		t.Fatalf("零行快照错误: %+v", res.Snapshot)
	}
}

func TestWriteDeniedMapsToPermission(t *testing.T) {
	_, s, r := fixture(t)
	r.sessReadOnly = true
	_, err := s.Run(context.Background(), request("INSERT INTO servers VALUES (1)"))
	if !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("写拒绝应映射为权限错误: %+v", err)
	}
	if !strings.Contains(err.(*core.Error).Message, "只读会话拒绝写入") {
		t.Fatalf("文案应说明只读拒绝: %s", err.(*core.Error).Message)
	}
}

func TestSQLServerErrorPassthrough(t *testing.T) {
	_, s, r := fixture(t)
	r.err = core.NewError(core.ErrInternal, "pg", "ERROR syntax error at or near 'SELEC 1'", nil)
	_, err := s.Run(context.Background(), request("SELEC 1"))
	if err == nil || !strings.Contains(err.(*core.Error).Message, "syntax error") {
		t.Fatalf("服务器错误描述应传递到消息区: %+v", err)
	}
}

func TestRequestFrozenIntoSnapshot(t *testing.T) {
	_, s, _ := fixture(t)
	req := request("SELECT 1")
	req.Target.Database = "frozen-db"
	res, err := s.Run(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	snap := res.Snapshot
	if snap.Target != req.Target || snap.SQL != req.SQL {
		t.Fatalf("快照未冻结请求: %+v", snap)
	}
	if snap.RunID == "" {
		t.Fatal("快照缺少 RunID")
	}
	if snap.CompletedAt.IsZero() {
		t.Fatal("快照缺少完成时间")
	}
}

func TestValidation(t *testing.T) {
	_, s, _ := fixture(t)
	cases := []Request{
		{Target: roTarget(), SQL: "SELECT 1"}, // 无会话
		{SessionID: "s", SQL: "SELECT 1"},     // 无目标
		{SessionID: "s", Target: roTarget()},  // 空语句
		{SessionID: "s", SQL: "SELECT 1", Target: core.Target{AssetID: core.NewAssetID(), Driver: core.DriverPostgres}}, // 无主机/凭据
	}
	for i, req := range cases {
		if _, err := s.Run(context.Background(), req); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %d 应拒绝: %v", i, err)
		}
	}
	// 未注册驱动。
	req := request("SELECT 1")
	req.Target.Driver = "mysql"
	if _, err := s.Run(context.Background(), req); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未注册驱动应拒绝: %v", err)
	}
}

func TestCredentialFailureClassified(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, failingResolver{})
	s.RegisterRunner(core.DriverPostgres, &fakeRunner{})
	_, err := s.Run(context.Background(), request("SELECT 1"))
	if !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("凭据缺失应保留分类: %+v", err)
	}
}

type failingResolver struct{}

func (failingResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return nil, core.NewError(core.ErrNotFound, "cred", "凭据引用不存在", nil)
}

func TestCustomTimeoutAndPreview(t *testing.T) {
	_, s, r := fixture(t)
	req := request("SELECT 1")
	req.Preview = 5
	req.Timeout = 500 * time.Millisecond
	if _, err := s.Run(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if r.lastLimit != 5 {
		t.Fatalf("自定义预览未生效: %d", r.lastLimit)
	}
}

func TestTimeoutExpiry(t *testing.T) {
	_, s, r := fixture(t)
	r.delay = 200 * time.Millisecond
	req := request("SELECT pg_sleep(1)")
	req.Timeout = 30 * time.Millisecond
	_, err := s.Run(context.Background(), req)
	if !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("超时应映射: %+v", err)
	}
	if !r.lastCancelled {
		t.Fatal("超时应取消底层执行")
	}
}

func TestContextCancel(t *testing.T) {
	_, s, r := fixture(t)
	r.delay = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	_, err := s.Run(ctx, request("SELECT 1"))
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消应映射: %+v", err)
	}
}
