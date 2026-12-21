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

	mu        sync.Mutex
	notice    string
	finished  bool
	started   bool
	stopped   bool
	readErr   error
	pipe      *pipeEndpoint
	boot      *bootRegion
	frames    chan Frame
	done      chan struct{}
	stopCh    chan struct{}
	doneOnce  sync.Once
	stopOnce  sync.Once
	hello     Hello
	pending   map[uint64]*heldEvent
	startedAt time.Time
	readerOn  bool
}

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

func (e *Engine) Start(ctx context.Context) error {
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
		e.pending = map[uint64]*heldEvent{}
		e.frames = make(chan Frame, 256)
		e.done = make(chan struct{})
		e.stopCh = make(chan struct{})
		e.doneOnce, e.stopOnce = sync.Once{}, sync.Once{}
	}
	e.started = true
	e.startedAt = time.Now()
	e.mu.Unlock()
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
		return fmt.Errorf("创建本机 OCI 控制管道失败: %w", err)
	}
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		ep.close()
		return context.Canceled
	}
	e.pipe = ep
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

	connectCh := make(chan error, 1)
	connectHandle := ep.handle
	go func() {
		err := windows.ConnectNamedPipe(connectHandle, nil)
		if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			connectCh <- err
			return
		}
		connectCh <- nil
	}()

	if err := injectHook(e.cfg.PID, e.cfg); err != nil {
		ep.close()
		boot.close()
		return err
	}
	if aborted() {
		ep.close()
		boot.close()
		return context.Canceled
	}
	timeout := e.cfg.ConnectTimeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		ep.close()
		boot.close()
		return ctx.Err()
	case <-e.stopCh:
		ep.close()
		boot.close()
		return context.Canceled
	case <-timer.C:
		ep.close()
		boot.close()
		return errors.New("等待 Hook DLL 连接超时：注入已返回但目标进程未建立控制管道")
	case err := <-connectCh:
		if err != nil {
			ep.close()
			boot.close()
			return fmt.Errorf("等待 Hook DLL 连接失败: %w", err)
		}
	}

	e.mu.Lock()
	e.readerOn = true
	e.mu.Unlock()
	go e.readLoop()
	// HELLO must arrive before Start reports success.
	helloTimeout := time.NewTimer(5 * time.Second)
	defer helloTimeout.Stop()
	for {
		select {
		case <-ctx.Done():
			e.Stop(context.Background())
			return ctx.Err()
		case <-e.stopCh:
			e.Stop(context.Background())
			return context.Canceled
		case <-helloTimeout.C:
			e.Stop(context.Background())
			return errors.New("Hook DLL 已连接但未发送 HELLO 握手")
		case f := <-e.frames:
			if f.Type != FrameHello {
				continue
			}
			h, err := DecodeHello(f.Body)
			if err != nil {
				e.Stop(context.Background())
				return fmt.Errorf("OCI Hook HELLO 握手格式错误: %w", err)
			}
			if h.Protocol != uint32(Version) || h.PID != e.cfg.PID {
				e.Stop(context.Background())
				return fmt.Errorf("OCI Hook HELLO 不匹配: protocol=%d pid=%d", h.Protocol, h.PID)
			}
			e.hello = h
			_, _ = e.pipe.file.Write(EncodeControl(FrameCmdStart))
			e.setNotice(fmt.Sprintf("本机 OCI Hook 已附着 PID %d · SQL/绑定变量原文可能含敏感数据", e.cfg.PID))
			return nil
		case <-e.done:
			e.Stop(context.Background())
			return errors.New("OCI Hook 连接在握手完成前已断开")
		}
	}
}

func (e *Engine) readLoop() {
	defer e.closeDone()
	for {
		f, err := ReadFrame(e.pipe.file)
		if err != nil {
			e.mu.Lock()
			e.readErr = err
			if !e.stopped {
				if isGracefulPipeClose(err) || !processAlive(e.cfg.PID) {
					e.finished = true
					e.notice = "目标进程已退出，追踪已停止"
				} else {
					e.notice = "OCI Hook 协议或管道错误：" + err.Error()
				}
			}
			e.mu.Unlock()
			return
		}
		select {
		case e.frames <- f:
		case <-e.stopCh:
			return
		}
	}
}

func isGracefulPipeClose(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) ||
		errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
		errors.Is(err, windows.ERROR_NO_DATA)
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
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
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
	file, pipe, boot := e.pipe, e.pipe, e.boot
	e.mu.Unlock()
	if readerOn && file != nil && file.file != nil {
		_, _ = file.file.Write(EncodeControl(FrameCmdStop))
	}
	e.stopOnce.Do(func() { close(e.stopCh) })
	// Closing the server side makes the reader return immediately. The client
	// reads CMD_STOP from the pipe buffer, clears its tables and goes silent.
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

// Poll returns all events currently available. A SELECT statement is held
// briefly so its trailing FETCH_DONE can backfill RowCount and duration.
func (e *Engine) Poll(ctx context.Context) ([]tracer.TraceEvent, error) {
	e.mu.Lock()
	started := e.started
	e.mu.Unlock()
	if !started {
		return nil, nil
	}
	var frames []Frame
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case f := <-e.frames:
		frames = append(frames, f)
	case <-e.done:
		// Drain frames that arrived before EOF.
		for {
			select {
			case f := <-e.frames:
				frames = append(frames, f)
			default:
				goto drained
			}
		}
	}
drained:
	for i := 0; i < 256; i++ {
		select {
		case f := <-e.frames:
			frames = append(frames, f)
		default:
			goto processed
		}
	}
processed:
	if err := e.protocolError(); err != nil {
		return nil, err
	}
	now := time.Now()
	events := e.processFrames(frames, now)
	finished := e.Finished()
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
