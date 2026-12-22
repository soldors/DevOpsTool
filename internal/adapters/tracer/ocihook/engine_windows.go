//go:build windows

package ocihook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"opstool/internal/adapters/tracer"
)

// Config describes one local OCI trace target.
type Config struct {
	PID            uint32
	AppName        string
	Host           string
	HookPath       string
	HookPath386    string
	InjectorPath   string
	SkipInject     bool
	ConnectTimeout time.Duration
	PollHold       time.Duration
	SlowMS         float64
	PipeName       string // test seam; normally generated per Start
	BootRegionName string // test seam; normally Local\OpsTool.OCIBoot.<pid>
}

type heldEvent struct {
	ev  tracer.TraceEvent
	at  time.Time
	seq uint64
}

// Engine implements the cmd/opstool tracerSessionEngine contract for
// ModeLocalOCI. It is also usable directly by integration tests.
type Engine struct {
	cfg Config

	mu                   sync.Mutex
	notice               string
	finished             bool
	started              bool
	stopped              bool
	readErr              error
	pipe                 *pipeEndpoint
	control              *pipeEndpoint
	boot                 *bootRegion
	frames               chan Frame
	done                 chan struct{}
	stopCh               chan struct{}
	doneOnce             sync.Once
	stopOnce             sync.Once
	hello                Hello
	pending              map[uint64]*heldEvent
	startedAt            time.Time
	readerOn             bool
	readCtx              context.Context
	readCancel           context.CancelFunc
	lastHeartbeat        time.Time
	heartbeatCount       uint64
	lastHeartbeatDropped uint64
}

const heartbeatStaleAfter = 45 * time.Second

var ErrTargetExited = errors.New("ocihook: 目标进程已退出，追踪已停止")

func NewEngine(cfg Config) *Engine {
	return &Engine{
		cfg: cfg, frames: make(chan Frame, 256), done: make(chan struct{}),
		stopCh: make(chan struct{}), pending: map[uint64]*heldEvent{},
	}
}

func (e *Engine) Mode() tracer.Mode { return tracer.ModeLocalOCI }

func (e *Engine) Notice() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.notice
}

func (e *Engine) setNotice(s string) {
	e.mu.Lock()
	e.notice = s
	e.mu.Unlock()
}

func (e *Engine) HeartbeatCount() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.heartbeatCount
}

func (e *Engine) LastHeartbeat() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastHeartbeat
}

// Finished reports that the pipe reader ended (target exit, EOF or protocol
// error). cmd/opstool converts this to tracerStopped without marking a red error.
func (e *Engine) Finished() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.finished
}

func (e *Engine) closeDone() { e.doneOnce.Do(func() { close(e.done) }) }

func (e *Engine) exitNotice() string {
	if n := e.Notice(); n != "" {
		return n
	}
	return "目标进程已退出，追踪已停止"
}

func (e *Engine) Start(ctx context.Context) (retErr error) {
	if e.cfg.PID == 0 || e.cfg.PID == uint32(os.Getpid()) {
		return errors.New("无效的本机 OCI 追踪目标进程")
	}
	e.mu.Lock()
	if e.started {
		if !e.stopped {
			e.mu.Unlock()
			return errors.New("OCI Hook 追踪已经启动")
		}
		// Re-use the same Engine after Stop (e.g. the user starts the same PID
		// again). The old reader has exited; only a fresh pipe/boot generation is
		// needed, the target-side DLL stays loaded.
		e.started, e.stopped, e.finished, e.readErr, e.readerOn = false, false, false, nil, false
		e.notice, e.hello = "", Hello{}
		e.pipe, e.control, e.boot = nil, nil, nil
		e.readCtx, e.readCancel = nil, nil
		e.lastHeartbeat, e.heartbeatCount = time.Time{}, 0
		e.pending = map[uint64]*heldEvent{}
		e.frames = make(chan Frame, 256)
		e.done = make(chan struct{})
		e.stopCh = make(chan struct{})
		e.doneOnce, e.stopOnce = sync.Once{}, sync.Once{}
	}
	e.started = true
	e.startedAt = time.Now()
	e.mu.Unlock()
	defer func() {
		if retErr != nil {
			e.Stop(context.Background())
		}
	}()
	aborted := func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.stopped
	}

	token, err := randomToken16()
	if err != nil {
		return err
	}
	pipeName := e.cfg.PipeName
	if pipeName == "" {
		pipeName = pipeNameFor(os.Getpid(), e.cfg.PID, token)
	}
	ep, err := createPipeEndpoint(pipeName)
	if err != nil {
		return fmt.Errorf("创建本机 OCI 事件管道失败: %w", err)
	}
	ctrl, err := createControlPipeEndpoint(controlPipeNameFor(pipeName))
	if err != nil {
		ep.close()
		return fmt.Errorf("创建本机 OCI 控制管道失败: %w", err)
	}
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		ep.close()
		ctrl.close()
		return context.Canceled
	}
	e.pipe = ep
	e.control = ctrl
	e.mu.Unlock()

	var boot *bootRegion
	bootDeadline := time.Now().Add(1500 * time.Millisecond)
	for {
		if e.cfg.BootRegionName != "" {
			boot, err = createBootRegionNamed(e.cfg.BootRegionName, e.cfg.PID, pipeName)
		} else {
			boot, err = createBootRegion(e.cfg.PID, pipeName)
		}
		if err == nil || !errors.Is(err, errBootMappingExists) || time.Now().After(bootDeadline) {
			break
		}
		// A previous session's DLL control thread may still hold the old
		// Local\ mapping for one polling tick. Wait for it to disappear rather
		// than inheriting an object we did not create ourselves.
		select {
		case <-ctx.Done():
			ep.close()
			return ctx.Err()
		case <-e.stopCh:
			ep.close()
			return context.Canceled
		case <-time.After(25 * time.Millisecond):
		}
	}
	if err != nil {
		ep.close()
		return fmt.Errorf("创建 OCI Hook 引导映射失败: %w", err)
	}
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		ep.close()
		boot.close()
		return context.Canceled
	}
	e.boot = boot
	e.mu.Unlock()

	connectCh := make(chan error, 2)
	connectOne := func(handle windows.Handle) {
		err := windows.ConnectNamedPipe(handle, nil)
		if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			connectCh <- err
			return
		}
		connectCh <- nil
	}
	go connectOne(ep.handle)
	go connectOne(ctrl.handle)

	if err := injectHook(e.cfg.PID, e.cfg); err != nil {
		return err
	}
	if aborted() {
		return context.Canceled
	}
	timeout := e.cfg.ConnectTimeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for connected := 0; connected < 2; {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-e.stopCh:
			return context.Canceled
		case <-timer.C:
			return errors.New("等待 Hook DLL 连接超时：注入已返回但目标进程未同时建立事件与控制管道")
		case err := <-connectCh:
			if err != nil {
				return fmt.Errorf("等待 Hook DLL 连接失败: %w", err)
			}
			connected++
		}
	}

	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return context.Canceled
	}
	e.readerOn = true
	frames := e.frames
	file := ep.file
	doneCh := e.done
	readCtx, readCancel := context.WithCancel(context.Background())
	e.readCtx, e.readCancel = readCtx, readCancel
	e.mu.Unlock()
	// The reader lifetime is owned by this Engine, not by the caller's Start
	// probe context. Once Start returns, the probe context is canceled by the
	// UI but an idle trace must keep reading until Stop or target exit.
	go e.readLoop(file, frames, readCtx, doneCh)
	// HELLO must arrive before Start reports success.
	helloTimeout := time.NewTimer(5 * time.Second)
	defer helloTimeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-e.stopCh:
			return context.Canceled
		case <-helloTimeout.C:
			return errors.New("Hook DLL 已连接但未发送 HELLO 握手")
		case f := <-frames:
			if f.Type != FrameHello {
				continue
			}
			h, err := DecodeHello(f.Body)
			if err != nil {
				return fmt.Errorf("OCI Hook HELLO 握手格式错误: %w", err)
			}
			if h.Protocol != uint32(Version) || h.PID != e.cfg.PID {
				return fmt.Errorf("OCI Hook HELLO 不匹配: protocol=%d pid=%d", h.Protocol, h.PID)
			}
			e.mu.Lock()
			e.hello = h
			e.mu.Unlock()
			if _, err := ctrl.file.Write(EncodeControl(FrameCmdStart)); err != nil {
				return fmt.Errorf("发送 OCI Hook 启动命令失败: %w", err)
			}
			e.setNotice(fmt.Sprintf("本机 OCI Hook 已附着 PID %d · SQL/绑定变量原文可能含敏感数据", e.cfg.PID))
			return nil
		case <-e.done:
			return errors.New("OCI Hook 连接在握手完成前已断开")
		}
	}
}

func (e *Engine) readLoop(file *os.File, frames chan Frame, readCtx context.Context, done chan struct{}) {
	// Close the channel captured for this Start. A later Start replaces e.done;
	// an old reader must never close the new run's completion channel.
	defer close(done)
	for {
		f, err := ReadFrame(file)
		if err != nil {
			e.mu.Lock()
			stopped := e.stopped
			e.mu.Unlock()
			gracefulNotice := ""
			if !stopped && isGracefulPipeClose(err) {
				gracefulNotice = gracefulCloseNotice(e.cfg.PID)
			}
			e.mu.Lock()
			e.readErr = err
			if !e.stopped {
				if gracefulNotice != "" {
					e.finished = true
					e.notice = gracefulNotice
				} else if !processAlive(e.cfg.PID) {
					e.finished = true
					e.notice = "目标进程已退出，追踪已停止"
				} else {
					e.notice = "OCI Hook 协议或管道错误：" + err.Error()
				}
			}
			e.mu.Unlock()
			return
		}
		if f.Type == FrameHeartbeat {
			if hb, err := DecodeHeartbeat(f.Body); err == nil {
				e.mu.Lock()
				e.lastHeartbeat = time.Now()
				e.heartbeatCount++
				e.lastHeartbeatDropped = hb.Dropped
				e.mu.Unlock()
			}
			continue
		}
		select {
		case frames <- f:
		case <-readCtx.Done():
			return
		}
	}
}

func isGracefulPipeClose(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) ||
		errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
		errors.Is(err, windows.ERROR_NO_DATA)
}

// gracefulCloseNotice prefers the exit notice when the process handle has
// already become signaled by the time the pipe EOF is observed. There can be a
// small race during process teardown, so poll the handle briefly before
// classifying it as an unexpected disconnect of a still-alive target.
func gracefulCloseNotice(pid uint32) string {
	if !processAlive(pid) {
		return "目标进程已退出，追踪已停止"
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		if !processAlive(pid) {
			return "目标进程已退出，追踪已停止"
		}
	}
	return "OCI Hook 连接已断开，追踪已停止"
}

func (e *Engine) protocolError() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.readErr != nil && !isGracefulPipeClose(e.readErr) && !e.stopped && !e.finished {
		return fmt.Errorf("OCI Hook 协议或管道错误: %w", e.readErr)
	}
	return nil
}

func processAlive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	if err != nil {
		return false
	}
	return ev == uint32(windows.WAIT_TIMEOUT)
}

// Stop sends CMD_STOP, clears the native state tables and disconnects the
// pipe. It NEVER unloads the hook DLL from the target process.
func (e *Engine) Stop(ctx context.Context) error {
	e.mu.Lock()
	if e.stopped || !e.started {
		e.stopped = true
		e.mu.Unlock()
		return nil
	}
	e.stopped = true
	e.notice = "追踪已停止"
	readerOn := e.readerOn
	ctrl, pipe, boot := e.control, e.pipe, e.boot
	readCancel := e.readCancel
	e.mu.Unlock()
	if readerOn && ctrl != nil && ctrl.file != nil {
		_, _ = ctrl.file.Write(EncodeControl(FrameCmdStop))
	}
	if readCancel != nil {
		readCancel()
	}
	e.stopOnce.Do(func() { close(e.stopCh) })
	// Closing the server side makes the reader return immediately. The client
	// reads CMD_STOP from the control pipe buffer, clears its tables and goes silent.
	if ctrl != nil {
		ctrl.close()
	}
	if pipe != nil {
		pipe.close()
	}
	if boot != nil {
		boot.close()
	}
	if readerOn {
		select {
		case <-e.done:
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

func selectLikeSQL(sql string) bool {
	s := strings.ToUpper(strings.TrimSpace(sql))
	return strings.HasPrefix(s, "SELECT") || strings.HasPrefix(s, "WITH")
}

func (e *Engine) convertOptions() ConvertOptions {
	return ConvertOptions{TargetPID: int(e.cfg.PID), AppName: e.cfg.AppName, Host: e.cfg.Host, SlowMS: e.cfg.SlowMS}
}

func (e *Engine) processFrames(frames []Frame, now time.Time) []tracer.TraceEvent {
	var out []tracer.TraceEvent
	for _, f := range frames {
		switch f.Type {
		case FrameSQLExec:
			ex, err := DecodeSQLExec(f.Flags, f.Body)
			if err != nil {
				e.setNotice("OCI Hook 协议帧损坏：" + err.Error())
				continue
			}
			ev := ConvertSQLExec(f.Flags, ex, e.convertOptions())
			ev.ID = fmt.Sprintf("oci:%d", ex.Seq)
			if selectLikeSQL(ex.SQL) && ex.OraCode == 0 && f.Flags&FlagIsError == 0 {
				e.pending[ex.Seq] = &heldEvent{ev: ev, at: now, seq: ex.Seq}
				continue
			}
			out = append(out, ev)
		case FrameFetchDone:
			fd, err := DecodeFetchDone(f.Body)
			if err != nil {
				e.setNotice("OCI Hook FETCH 帧损坏：" + err.Error())
				continue
			}
			if h, ok := e.pending[fd.ExecSeq]; ok {
				h.ev.RowCount = fd.RowCount
				h.ev.DurationMS += float64(fd.FetchDurationUS) / 1000.0
				if h.ev.DurationMS >= 500 && e.cfg.SlowMS <= 0 {
					h.ev.Slow = true
				} else if e.cfg.SlowMS > 0 && h.ev.DurationMS >= e.cfg.SlowMS {
					h.ev.Slow = true
				}
				out = append(out, h.ev)
				delete(e.pending, fd.ExecSeq)
			} else {
				// The execution event was already emitted (e.g. a long-running
				// fetch outlived the short hold window). Return a lightweight
				// backfill marker; cmd/opstool applies it to the ring entry by ID.
				out = append(out, tracer.TraceEvent{
					Engine: tracer.EngineOracle, Kind: tracer.KindSQL, OracleSample: "本机 OCI",
					At: time.Unix(0, fd.TimestampUnixNs), RowCount: fd.RowCount,
					DurationMS: float64(fd.FetchDurationUS) / 1000.0,
					Raw: map[string]string{
						"ociBackfillID":         fmt.Sprintf("oci:%d", fd.ExecSeq),
						"ociBackfillRows":       strconv.FormatInt(fd.RowCount, 10),
						"ociBackfillDurationUS": strconv.FormatUint(fd.FetchDurationUS, 10),
					},
				})
			}
		case FrameTxEvent:
			tx, err := DecodeTxEvent(f.Body)
			if err != nil {
				e.setNotice("OCI Hook 事务帧损坏：" + err.Error())
				continue
			}
			ev := ConvertTxEvent(tx, e.convertOptions())
			ev.ID = fmt.Sprintf("oci:%d", tx.Seq)
			out = append(out, ev)
		}
	}
	hold := e.cfg.PollHold
	if hold <= 0 {
		hold = 400 * time.Millisecond
	}
	for seq, h := range e.pending {
		if now.Sub(h.at) >= hold {
			out = append(out, h.ev)
			delete(e.pending, seq)
		}
	}
	return out
}

// Poll returns all events currently available. It never waits for new frames
// or for ctx: an idle target is healthy and must not turn into a deadline
// error. A SELECT statement is held briefly in memory so its trailing
// FETCH_DONE can backfill RowCount and duration.
func (e *Engine) Poll(ctx context.Context) ([]tracer.TraceEvent, error) {
	_ = ctx // retained for the tracerSessionEngine contract; Poll is non-blocking
	e.mu.Lock()
	started := e.started
	e.mu.Unlock()
	if !started {
		return nil, nil
	}
	var frames []Frame
	for len(frames) < 512 {
		select {
		case f := <-e.frames:
			frames = append(frames, f)
		default:
			goto drained
		}
	}
drained:
	if err := e.protocolError(); err != nil {
		return nil, err
	}
	now := time.Now()
	e.mu.Lock()
	hb := e.lastHeartbeat
	finished := e.finished
	stopped := e.stopped
	e.mu.Unlock()
	if !finished && !stopped && !hb.IsZero() && now.Sub(hb) > heartbeatStaleAfter && !processAlive(e.cfg.PID) {
		// The pipe reader normally detects EOF first and owns the final batch.
		// This is only a last-resort notice: never mark finished here (that
		// could drop frames still queued for the next Poll) and never fail an
		// alive idle target.
		e.mu.Lock()
		if !e.finished && !e.stopped {
			e.notice = "目标进程已退出，追踪已停止"
		}
		e.mu.Unlock()
	}
	events := e.processFrames(frames, now)
	finished = e.Finished()
	if len(events) == 0 || finished {
		// Release held SELECTs whose fetch summary did not arrive in time. On a
		// graceful target exit release all of them so the final batch is not lost.
		hold := e.cfg.PollHold
		if hold <= 0 {
			hold = 400 * time.Millisecond
		}
		for seq, h := range e.pending {
			if finished || now.Sub(h.at) >= hold {
				events = append(events, h.ev)
				delete(e.pending, seq)
			}
		}
	}
	return events, nil
}

// ReadBindings is not needed: ModeLocalOCI already holds complete binding
// values on each TraceEvent and needs no server round-trip.

// DebugState is a small read-only snapshot for tests.
func (e *Engine) DebugState() (hello Hello, finished bool, notice string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.hello, e.finished, e.notice
}
