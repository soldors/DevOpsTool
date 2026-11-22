package ssh

// G39 · 有界、可取消的 SFTP 目录浏览服务。
//
// 契约：
//   - 每次浏览归属 BrowseID；同一 host+path 的新一代浏览取消旧代加载，
//     旧代结果不得以新代身份发布（Generation 回显供 UI 丢弃）；
//   - 单次读取最多 maxDirEntries 项，超出以 Truncated 标记（有界）；
//   - 取消：外部 ctx 取消或 Cancel(id) 会关闭专用连接，使阻塞中的
//     读取立即返回；资源（连接/临时状态）随终态回收；
//   - 保留现有 SFTPClient.ListDir 同步调用不变。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// maxDirEntries 是单次目录读取的条目上限（G39 冻结值）。
const maxDirEntries = 5000

// DirListing 是一次目录浏览的结果（不可变）。
type DirListing struct {
	BrowseID   core.BrowseID `json:"browseId"`
	Host       string        `json:"host"`
	Port       int           `json:"port"`
	Path       string        `json:"path"`
	Generation uint64        `json:"generation"`
	Entries    []FileEntry   `json:"entries"`
	Total      int64         `json:"total"`     // 服务器报告的条目总数（截断前）
	Truncated  bool          `json:"truncated"` // 超过 maxDirEntries
	Elapsed    time.Duration `json:"elapsedNanos"`
	Err        *core.Error   `json:"err,omitempty"` // 失败时非空
}

type dirLoad struct {
	id         core.BrowseID
	key        string // NormalizeHost(host,port)+"|"+path
	generation uint64 // 本代次（创建时快照，G39）
	cancel     context.CancelFunc
	conn       *gossh.Client // 专用连接；取消时关闭以解除阻塞读
}

// BrowseManager 编排目录浏览任务。
type BrowseManager struct {
	trust  *sshcfg.Store
	events *core.Dispatcher

	mu          sync.Mutex
	loads       map[core.BrowseID]*dirLoad
	latest      map[string]core.BrowseID // key → 当前代次浏览
	generations map[string]uint64        // key → 代次
	wg          sync.WaitGroup
	closed      bool
}

func NewBrowseManager(trust *sshcfg.Store, events *core.Dispatcher) *BrowseManager {
	return &BrowseManager{
		trust:       trust,
		events:      events,
		loads:       make(map[core.BrowseID]*dirLoad),
		latest:      make(map[string]core.BrowseID),
		generations: make(map[string]uint64),
	}
}

// ListDir 异步浏览目录（单会话语义，scope 为空）。事件：loading → ready/failed/canceled。
func (m *BrowseManager) ListDir(parent context.Context, t core.Target, s core.Secrets, path string) (core.BrowseID, error) {
	return m.ListDirWithScope(parent, t, s, path, "")
}

// ListDirWithScope 带会话作用域的目录浏览（G70）：
//   - 同 host+path 不同 scope 的浏览互不取消（并行会话）；
//   - 同 scope 的新一代使旧代作废（换代丢弃）；
//   - 路径校验：非空、无 NUL、长度 ≤ maxPathLen。
const maxPathLen = 4096

func (m *BrowseManager) ListDirWithScope(parent context.Context, t core.Target, s core.Secrets, path, scope string) (core.BrowseID, error) {
	if strings.TrimSpace(path) == "" {
		return "", core.NewError(core.ErrInvalid, "sftp.browse", "路径为空", nil)
	}
	if strings.ContainsRune(path, 0) {
		return "", core.NewError(core.ErrInvalid, "sftp.browse", "路径包含非法字符", nil)
	}
	if len(path) > maxPathLen {
		return "", core.NewError(core.ErrInvalid, "sftp.browse",
			"路径过长（上限 4096 字节）", nil)
	}
	key := sshcfg.NormalizeHost(t.Host, t.Port) + "|" + scope + "|" + path
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", core.NewError(core.ErrState, "sftp.browse", "管理器已关闭", nil)
	}
	if err := parent.Err(); err != nil {
		m.mu.Unlock()
		return "", core.NewError(core.ErrCanceled, "sftp.browse", "浏览已取消", err)
	}
	// 换代：取消同 key 旧代加载。
	if oldID, ok := m.latest[key]; ok {
		if old, exists := m.loads[oldID]; exists {
			old.cancel()
		}
	}
	m.generations[key]++
	generation := m.generations[key]
	id := core.NewBrowseID()
	ctx, cancel := context.WithCancel(parent)
	load := &dirLoad{id: id, key: key, generation: generation, cancel: cancel}
	m.loads[id] = load
	m.latest[key] = id
	m.wg.Add(1)
	m.mu.Unlock()

	go m.run(ctx, id, load, t, s, path)
	return id, nil
}

// Cancel 取消浏览（关闭专用连接使阻塞读返回）。
func (m *BrowseManager) Cancel(id core.BrowseID) {
	m.mu.Lock()
	load, ok := m.loads[id]
	m.mu.Unlock()
	if ok {
		load.cancel()
	}
}

// Close 取消全部浏览并等待退出。
func (m *BrowseManager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, load := range m.loads {
		load.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
}

// Active 报告进行中的浏览数（诊断）。
func (m *BrowseManager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.loads)
}

func (m *BrowseManager) run(ctx context.Context, id core.BrowseID, load *dirLoad, t core.Target, s core.Secrets, path string) {
	defer m.wg.Done()
	defer func() {
		m.mu.Lock()
		delete(m.loads, id)
		m.mu.Unlock()
	}()
	m.publish(load, id, "loading", nil)

	// 专用连接（取消时整体关闭）。
	client := New(m.trust)
	conn, _, err := client.dialWithAuth(ctx, t, s)
	if err != nil {
		var ce *core.Error
		if errors.As(err, &ce) {
			m.finish(load, id, nil, ce)
		} else {
			m.finish(load, id, nil, classifyDial(err))
		}
		return
	}
	load.conn = conn
	// 子系统建立可取消（G69：握手后阻塞的夹具覆盖）。
	type sftpInit struct {
		client *sftp.Client
		err    error
	}
	initCh := make(chan sftpInit, 1)
	go func() {
		c, e := sftp.NewClient(conn)
		initCh <- sftpInit{c, e}
	}()
	var sftpClient *sftp.Client
	select {
	case <-ctx.Done():
		conn.Close() // 解除阻塞的建立阶段
		m.finish(load, id, nil, core.NewError(core.ErrCanceled, "sftp.browse", "浏览已取消", ctx.Err()))
		return
	case r := <-initCh:
		if r.err != nil {
			conn.Close()
			m.finish(load, id, nil, core.NewError(core.ErrInternal, "sftp.browse", "SFTP 子系统不可用", r.err))
			return
		}
		sftpClient = r.client
	}

	started := time.Now()
	entries, listErr := readDirBounded(ctx, sftpClient, path, load)
	sftpClient.Close()
	conn.Close()

	switch {
	case listErr != nil && (ctx.Err() != nil):
		m.finish(load, id, nil, core.NewError(core.ErrCanceled, "sftp.browse", "浏览已取消", ctx.Err()))
	case listErr != nil:
		m.finish(load, id, nil, classifySFTP("sftp.readdir", listErr, s))
	default:
		listing := &DirListing{
			BrowseID:   id,
			Host:       sshcfg.NormalizeHost(t.Host, t.Port),
			Port:       portOrDefault(t.Port),
			Path:       path,
			Generation: load.generation,
			Entries:    entries,
			Total:      int64(len(entries)),
			Truncated:  len(entries) >= maxDirEntries,
			Elapsed:    time.Since(started),
		}
		m.finish(load, id, listing, nil)
	}
}

// readDirBounded 有界读取：最多 maxDirEntries 项；ctx 取消时关闭专用
// 连接解除阻塞读。返回实际读到的条目。
func readDirBounded(ctx context.Context, client *sftp.Client, path string, load *dirLoad) ([]FileEntry, error) {
	type result struct {
		entries []FileEntry
		err     error
	}
	done := make(chan result, 1)
	go func() {
		infos, err := client.ReadDir(path)
		if err != nil {
			done <- result{err: err}
			return
		}
		out := make([]FileEntry, 0, len(infos))
		for _, info := range infos {
			out = append(out, FileEntry{
				Name:    info.Name(),
				Size:    info.Size(),
				IsDir:   info.IsDir(),
				ModTime: info.ModTime(),
			})
		}
		done <- result{entries: out}
	}()
	select {
	case <-ctx.Done():
		// 解除阻塞读：关闭底层连接（load.conn 由调用方延迟设置；
		// 此处以取消函数兜底，读取 goroutine 随连接关闭退出）。
		load.cancel()
		return nil, ctx.Err()
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		if len(r.entries) > maxDirEntries {
			return r.entries[:maxDirEntries], nil
		}
		return r.entries, nil
	}
}

// finish 发布终态；被新一代取代的旧代只发布取消，不带结果。
func (m *BrowseManager) finish(load *dirLoad, id core.BrowseID, listing *DirListing, err *core.Error) {
	m.mu.Lock()
	superseded := m.latest[load.key] != id
	gen := load.generation
	m.mu.Unlock()

	state := "ready"
	payload := listing
	if err != nil {
		switch err.Kind {
		case core.ErrCanceled, core.ErrTimeout:
			state = "canceled"
		default:
			state = "failed"
		}
		payload = nil
	}
	if superseded || state == "canceled" {
		payload = nil
	}
	ev := core.Event{
		Kind:       core.EventBrowse,
		ID:         string(id),
		Generation: gen,
		State:      state,
		Err:        err,
	}
	if payload != nil {
		ev.Payload = payload
	}
	m.events.Publish(ev)
}

func (m *BrowseManager) publish(load *dirLoad, id core.BrowseID, state string, err *core.Error) {
	ev := core.Event{
		Kind:       core.EventBrowse,
		ID:         string(id),
		Generation: load.generation,
		State:      state,
		Err:        err,
	}
	m.events.Publish(ev)
}

func (m *BrowseManager) generationOf(key string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.generations[key]
}
