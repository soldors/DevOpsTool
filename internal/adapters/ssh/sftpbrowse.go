package ssh

// G39 · 有界、可取消的 SFTP 目录浏览服务。
//
// 契约：
//   - 每次浏览归属 BrowseID；同一 host+path 的新一代浏览取消旧代加载，
//     旧代结果不得以新代身份发布（Generation 回显供 UI 丢弃）；
//   - 单次读取最多 maxDirEntries 项，超出以 Truncated 标记（有界）；
//   - 取消：外部 ctx 取消或 Cancel(id) 会关闭本次浏览使用的连接或 SFTP 通道，
//     使阻塞中的读取立即返回；资源（连接/通道/临时状态）随终态回收；
//   - 连接：默认每次浏览使用专用连接；ListDirWithClient 可复用调用方已连接的
//     SSH 客户端（在其上打开 SFTP 通道，免去重复握手），通道失效时本次浏览
//     自动回退专用连接；
//   - DirListing.Path 是解析后的真实绝对路径（RealPath 不可用时回退请求路径）；
//   - 符号链接条目带 IsSymlink；指向目录的软链经有界 Stat 探测后归入目录；
//   - 保留现有 SFTPClient.ListDir 同步调用不变。

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

const (
	// maxDirEntries 是单次目录读取的条目上限（G39 冻结值）。
	maxDirEntries = 5000
	// maxSymlinkProbes 限制单次浏览探测软链目标的条目数，symlinkProbeWorkers
	// 限制探测并发，避免大目录下的请求风暴。
	maxSymlinkProbes    = 200
	symlinkProbeWorkers = 8
)

// DirListing 是一次目录浏览的结果（不可变）。
type DirListing struct {
	BrowseID   core.BrowseID `json:"browseId"`
	Host       string        `json:"host"`
	Port       int           `json:"port"`
	Path       string        `json:"path"` // 解析后的真实绝对路径
	Generation uint64        `json:"generation"`
	Entries    []FileEntry   `json:"entries"`
	Total      int64         `json:"total"`     // 服务器报告的条目总数（截断前）
	Truncated  bool          `json:"truncated"` // 超过 maxDirEntries
	Elapsed    time.Duration `json:"elapsedNanos"`
	Err        *core.Error   `json:"err,omitempty"` // 失败时非空
}

type dirLoad struct {
	id         core.BrowseID
	key        string // NormalizeHost(host,port)+"|"+scope+"|"+path
	generation uint64 // 本代次（创建时快照，G39）
	cancel     context.CancelFunc
	conn       *Conn  // 专用连接；取消时关闭以解除阻塞读
	scope      string // 会话作用域（复用通道的缓存键）
	slot       *reuseSlot
}

// reuseSlot 按会话作用域缓存一条空闲的 SFTP 通道。通道被浏览取走后独占使用
// （取消时可安全关闭），用完且仍然健康才回池。
type reuseSlot struct {
	owner   *gossh.Client
	opening bool
	idle    *sftp.Client
}

// BrowseManager 编排目录浏览任务。
type BrowseManager struct {
	trust  *sshcfg.Store
	events *core.Dispatcher

	mu          sync.Mutex
	loads       map[core.BrowseID]*dirLoad
	latest      map[string]core.BrowseID // key → 当前代次浏览
	generations map[string]uint64        // key → 代次
	reuse       map[string]*reuseSlot    // scope → 空闲复用通道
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
		reuse:       make(map[string]*reuseSlot),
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
	return m.ListDirWithClient(parent, t, s, path, scope, nil)
}

// ListDirWithClient 在 ListDirWithScope 之上复用已连接会话的 SSH 客户端：
// reuse 须是 scope 当前活跃的 *gossh.Client（nil 等价于不复用）。浏览在其上
// 打开 SFTP 通道并按 scope 缓存空闲通道；客户端已更换或关闭时通道自动销毁，
// 本次浏览回退专用连接。取消只关闭本次浏览占用的通道，不影响共享的 SSH 连接。
func (m *BrowseManager) ListDirWithClient(parent context.Context, t core.Target, s core.Secrets, path, scope string, reuse *gossh.Client) (core.BrowseID, error) {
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
	load := &dirLoad{id: id, key: key, generation: generation, cancel: cancel, scope: scope}
	var stale *sftp.Client
	if reuse != nil && scope != "" {
		slot := m.reuse[scope]
		if slot == nil || slot.owner != reuse {
			if slot != nil {
				stale = slot.idle
			}
			slot = &reuseSlot{owner: reuse}
			m.reuse[scope] = slot
		}
		load.slot = slot
	}
	m.loads[id] = load
	m.latest[key] = id
	m.wg.Add(1)
	m.mu.Unlock()

	go func() {
		if stale != nil {
			stale.Close()
		}
		m.run(ctx, id, load, t, s, path)
	}()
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

// ReleaseClient 释放会话作用域缓存的空闲 SFTP 通道。会话断开或重连后调用，
// 避免缓存通道滞留在已失效的 SSH 客户端上。
func (m *BrowseManager) ReleaseClient(scope string) {
	m.mu.Lock()
	slot := m.reuse[scope]
	delete(m.reuse, scope)
	m.mu.Unlock()
	if slot != nil && slot.idle != nil {
		slot.idle.Close()
	}
}

// Close 取消全部浏览并等待退出，随后释放缓存的复用通道。
func (m *BrowseManager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, load := range m.loads {
		load.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
	m.mu.Lock()
	slots := m.reuse
	m.reuse = nil
	m.mu.Unlock()
	for _, slot := range slots {
		if slot.idle != nil {
			slot.idle.Close()
		}
	}
}

// Active 报告进行中的浏览数（诊断）。
func (m *BrowseManager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.loads)
}

func (m *BrowseManager) run(ctx context.Context, id core.BrowseID, load *dirLoad, t core.Target, s core.Secrets, path string) {
	defer m.wg.Done()
	defer load.cancel()
	defer func() {
		m.mu.Lock()
		delete(m.loads, id)
		m.mu.Unlock()
	}()
	m.publish(load, id, "loading", nil)

	// 复用通道：在调用方已连接的 SSH 客户端上读取；通道失效再回退专用连接。
	if client, ok := m.acquireSFTP(ctx, load); ok {
		started := time.Now()
		entries, resolved, listErr := readDirBounded(ctx, client, path, load)
		usable := ctx.Err() == nil && (listErr == nil || sftpAnswered(listErr))
		m.releaseSFTP(load, client, usable)
		if ctx.Err() != nil || listErr == nil || sftpAnswered(listErr) {
			m.settle(ctx, load, id, t, s, path, time.Since(started), entries, resolved, listErr)
			return
		}
		// 传输层错误：底层 SSH 客户端已失效，回退专用连接重读。
	}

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
		c, e := sftp.NewClient(conn.Client)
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
	stopClose := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopClose()
	entries, resolved, listErr := readDirBounded(ctx, sftpClient, path, load)
	sftpClient.Close()
	conn.Close()
	m.settle(ctx, load, id, t, s, path, time.Since(started), entries, resolved, listErr)
}

// settle 按读取结果发布终态：取消、失败或携带真实路径的目录结果。
func (m *BrowseManager) settle(ctx context.Context, load *dirLoad, id core.BrowseID, t core.Target, s core.Secrets, path string, elapsed time.Duration, entries []FileEntry, resolved string, listErr error) {
	switch {
	case ctx.Err() != nil:
		m.finish(load, id, nil, core.NewError(core.ErrCanceled, "sftp.browse", "浏览已取消", ctx.Err()))
	case listErr != nil:
		m.finish(load, id, nil, classifySFTP("sftp.readdir", listErr, s))
	default:
		if resolved == "" {
			resolved = path
		}
		listing := &DirListing{
			BrowseID:   id,
			Host:       sshcfg.NormalizeHost(t.Host, t.Port),
			Port:       portOrDefault(t.Port),
			Path:       resolved,
			Generation: load.generation,
			Entries:    entries,
			Total:      int64(len(entries)),
			Truncated:  len(entries) >= maxDirEntries,
			Elapsed:    elapsed,
		}
		m.finish(load, id, listing, nil)
	}
}

// acquireSFTP 为复用路径取一条 SFTP 通道：优先取 scope 缓存的空闲通道，否则在
// 已连接的 SSH 客户端上新建。客户端不可用（nil、已关闭、子系统被拒）或 ctx
// 已取消时返回 false，由调用方回退专用连接。返回的通道由本次浏览独占。
func (m *BrowseManager) acquireSFTP(ctx context.Context, load *dirLoad) (*sftp.Client, bool) {
	slot := load.slot
	if slot == nil || ctx.Err() != nil {
		return nil, false
	}
	m.mu.Lock()
	if m.closed || m.reuse[load.scope] != slot || slot.opening {
		m.mu.Unlock()
		return nil, false
	}
	if client := slot.idle; client != nil {
		slot.idle = nil
		m.mu.Unlock()
		return client, true
	}
	// NewSession 本身不接受 context。即使服务器不答复开通道请求，每个会话也只留一个建立任务。
	slot.opening = true
	m.mu.Unlock()
	initCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ready := make(chan *sftp.Client)
	go func() {
		client := openBrowseChannel(initCtx, slot.owner)
		m.mu.Lock()
		slot.opening = false
		m.mu.Unlock()
		select {
		case ready <- client:
		case <-initCtx.Done():
			if client != nil {
				client.Close()
			}
		}
	}()
	select {
	case client := <-ready:
		return client, client != nil
	case <-initCtx.Done():
		return nil, false
	}
}

// 在子系统握手和协议协商期间只关闭本次浏览的通道，不关闭共享终端。
func openBrowseChannel(ctx context.Context, owner *gossh.Client) *sftp.Client {
	session, err := owner.NewSession()
	if err != nil {
		return nil
	}
	stop := context.AfterFunc(ctx, func() { session.Close() })
	keep := false
	defer func() {
		if !keep {
			stop()
			session.Close()
		}
	}()
	in, err := session.StdinPipe()
	if err != nil {
		return nil
	}
	out, err := session.StdoutPipe()
	if err != nil {
		return nil
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		return nil
	}
	go io.Copy(io.Discard, stderr)
	if err = session.RequestSubsystem("sftp"); err != nil {
		return nil
	}
	client, err := sftp.NewClientPipe(out, struct {
		io.Writer
		io.Closer
	}{in, session})
	if err != nil {
		return nil
	}
	if !stop() {
		client.Close()
		return nil
	}
	keep = true
	return client
}

// 仅允许归还给原先借出的槽位，不能复活已释放的缓存或替换新连接。
func (m *BrowseManager) releaseSFTP(load *dirLoad, client *sftp.Client, usable bool) {
	m.mu.Lock()
	slot := load.slot
	keep := usable && !m.closed && slot != nil && m.reuse[load.scope] == slot && slot.idle == nil
	if keep {
		slot.idle = client
	}
	m.mu.Unlock()
	if !keep {
		client.Close()
	}
}

// sftpAnswered 报告错误是否为服务器明确返回的操作结果（目录不存在、
// 权限不足等）：此时通道仍然可用。传输层错误（EOF、连接丢失）表示通道失效。
func sftpAnswered(err error) bool {
	if err == nil {
		return false
	}
	// pkg/sftp 把 NO_SUCH_FILE / PERMISSION_DENIED 归一化为标准哨兵错误。
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return true
	}
	var status *sftp.StatusError
	if !errors.As(err, &status) {
		return false
	}
	switch status.Code {
	case uint32(sftp.ErrSshFxNoConnection), uint32(sftp.ErrSshFxConnectionLost):
		return false
	}
	return true
}

// readDirBounded 有界读取：最多 maxDirEntries 项；解析真实绝对路径；探测指向
// 目录的符号链接。ctx 取消时由调用方关闭通道解除阻塞读。
func readDirBounded(ctx context.Context, client *sftp.Client, path string, load *dirLoad) ([]FileEntry, string, error) {
	type result struct {
		entries  []FileEntry
		resolved string
		err      error
	}
	done := make(chan result, 1)
	go func() {
		infos, err := client.ReadDirContext(ctx, path)
		if err != nil {
			done <- result{err: err}
			return
		}
		infos = infos[:min(len(infos), maxDirEntries)]
		out := make([]FileEntry, 0, len(infos))
		for _, info := range infos {
			out = append(out, fileEntryFromInfo(info))
		}

		resolved, realErr := client.RealPath(path)
		if realErr != nil || resolved == "" {
			resolved = path // 服务器不支持 RealPath 时回退请求路径
		}
		done <- result{entries: probeSymlinkDirs(ctx, client.Stat, path, out), resolved: resolved}
	}()
	select {
	case <-ctx.Done():
		// 解除阻塞读由调用方完成：关闭本次浏览独占的连接或通道。
		load.cancel()
		return nil, "", ctx.Err()
	case r := <-done:
		return r.entries, r.resolved, r.err
	}
}

// probeSymlinkDirs 对符号链接条目做有界并发 Stat 探测：目标为目录时归入目录组
// （可按目录进入）；死链或指向文件保持 IsDir=false。单次最多探测
// maxSymlinkProbes 条，ctx 取消后不再发起探测。
func probeSymlinkDirs(ctx context.Context, stat func(string) (os.FileInfo, error), dir string, entries []FileEntry) []FileEntry {
	prefix := dir
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	var pending []int
	for i := range entries {
		if entries[i].IsSymlink && !entries[i].IsDir {
			pending = append(pending, i)
			if len(pending) == maxSymlinkProbes {
				break
			}
		}
	}
	if len(pending) == 0 {
		return entries
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < min(symlinkProbeWorkers, len(pending)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					continue
				}
				if info, err := stat(prefix + entries[i].Name); err == nil && info.IsDir() {
					entries[i].IsDir = true
				}
			}
		}()
	}
	for _, i := range pending {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return entries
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
	if superseded {
		state = "canceled"
	}
	if state == "canceled" {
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
