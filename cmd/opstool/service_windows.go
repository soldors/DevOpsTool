package main

// D07/D10/D11/D17 · UI 侧服务接口与本地模拟适配器。
//
// 这些接口定义界面执行查询、导出、发送 API 请求、SSH/SFTP 时需要调用的形状。
// GLM 的后端通过小型适配器实现这些接口并接线；本文件提供 mockService，用带延迟的
// goroutine 模拟成功、空、进行中、失败、取消、超时，事件回投到 UI 线程。

import (
	"context"
	"fmt"
	"sync"
	"time"

	coreexec "opstool/internal/core/exec"
)

// runEvent 是执行服务的状态/结果事件，携带会话与运行 ID。
type runEvent struct {
	sessionID  int
	runID      string
	kind       runEventKind
	status     status
	result     *resultSnapshot
	diagnostic *coreexec.Diagnostic
	message    string
}

type runEventKind int

const (
	evtStatus runEventKind = iota // 状态变化（连接中/运行中/正在取消）
	evtResult                     // 终态结果（成功/空/失败/超时/取消）
)

// queryService 是执行服务接口（UI 侧）。
type queryService interface {
	// Submit 提交一次只读查询。返回的 runID 用于归属事件。
	Submit(ctx context.Context, req runRequest, emit func(runEvent)) string
	// Cancel 请求取消指定运行。
	Cancel(runID string)
}

type runRequest struct {
	sessionID int
	assetID   string
	database  string
	sql       string
	mode      runMode // 模拟不同的终态
}

type runMode int

const (
	runSuccess runMode = iota
	runEmpty
	runFail
	runSlow
	runTimeout
)

// exportService 是 CSV 导出服务接口。
type exportService interface {
	// Export 用已取回的结果快照 + 当前筛选/排序顺序导出。返回保存路径或错误。
	Export(ctx context.Context, snap resultSnapshot, rows []cellRow, path string) (string, error)
}

// apiService 是 API 请求服务接口。
type apiService interface {
	Send(ctx context.Context, req apiRequest, emit func(apiEvent)) int
	Cancel(reqID int)
}

type apiRequest struct {
	reqID  int
	method string
	url    string
	mode   apiMode
}

type apiMode int

const (
	apiOK apiMode = iota
	apiTimeout
	apiError
)

type apiEvent struct {
	reqID int
	kind  apiEventKind
	resp  *apiResponse
}

type apiEventKind int

const (
	apiEvtPending apiEventKind = iota
	apiEvtDone
)

// mockService 实现上述接口，用延迟模拟真实行为。
type mockService struct {
	// emitToUI 由窗口提供，把事件投递回 UI 线程执行。
	emitToUI   func(func())
	mu         sync.Mutex
	cancels    map[string]context.CancelFunc
	apiCancels map[int]context.CancelFunc
}

func newMockService() *mockService {
	return &mockService{cancels: map[string]context.CancelFunc{}, apiCancels: map[int]context.CancelFunc{}}
}

func (m *mockService) Submit(parent context.Context, req runRequest, emit func(runEvent)) string {
	ctx, cancel := context.WithCancel(parent)
	runID := fmt.Sprintf("run-%d-%d", req.sessionID, time.Now().UnixNano())
	m.mu.Lock()
	m.cancels[runID] = cancel
	m.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.cancels, runID)
			m.mu.Unlock()
		}()
		dispatch := func(e runEvent) {
			if m.emitToUI != nil {
				m.emitToUI(func() { emit(e) })
			} else {
				emit(e)
			}
		}
		dispatch(runEvent{sessionID: req.sessionID, runID: runID, kind: evtStatus, status: statusRunning})
		var delay time.Duration
		switch req.mode {
		case runSlow, runTimeout:
			delay = 1500 * time.Millisecond
		default:
			delay = 120 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			dispatch(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusCanceled, message: "已取消本次查询"})
			return
		case <-time.After(delay):
		}
		switch req.mode {
		case runEmpty:
			dispatch(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusDone, result: &resultSnapshot{
					runID: runID, source: req.assetID, assetID: req.assetID,
					columns: orderColumns(), rows: nil, eivedRows: 0,
					elapsed: 22 * time.Millisecond, completedAt: time.Now(), status: statusDone,
				}})
		case runFail:
			dispatch(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusFailed, message: "permission denied for relation sales.orders（只读会话拒绝写入或权限不足）"})
		case runTimeout:
			dispatch(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusTimeout, message: "查询超过 30s 超时已中止"})
		default:
			cols, rows := orderColumns(), orderRows()
			if req.assetID == "inventory-staging" {
				cols, rows = inventoryColumns(), inventoryRows()
			}
			dispatch(runEvent{sessionID: req.sessionID, runID: runID, kind: evtResult,
				status: statusDone, result: &resultSnapshot{
					runID: runID, source: req.assetID, assetID: req.assetID,
					columns: cols, rows: rows, eivedRows: len(rows),
					elapsed: 48 * time.Millisecond, completedAt: time.Now(), status: statusDone,
				}})
		}
	}()
	return runID
}

func (m *mockService) Cancel(runID string) {
	m.mu.Lock()
	cancel := m.cancels[runID]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *mockService) Export(ctx context.Context, snap resultSnapshot, rows []cellRow, path string) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(320 * time.Millisecond):
	}
	if err := writeCSV(ctx, path, snap.columns, rows); err != nil {
		return "", err
	}
	return path, nil
}

func (m *mockService) Send(parent context.Context, req apiRequest, emit func(apiEvent)) int {
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.apiCancels[req.reqID] = cancel
	m.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.apiCancels, req.reqID)
			m.mu.Unlock()
		}()
		dispatch := func(e apiEvent) {
			if m.emitToUI != nil {
				m.emitToUI(func() { emit(e) })
			} else {
				emit(e)
			}
		}
		dispatch(apiEvent{reqID: req.reqID, kind: apiEvtPending})
		var delay time.Duration
		switch req.mode {
		case apiTimeout:
			delay = 2000 * time.Millisecond
		default:
			delay = 300 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		switch req.mode {
		case apiTimeout:
			dispatch(apiEvent{reqID: req.reqID, kind: apiEvtDone, resp: &apiResponse{
				reqID: req.reqID, err: "请求超时（8s）", elapsed: 8 * time.Second,
			}})
		case apiError:
			dispatch(apiEvent{reqID: req.reqID, kind: apiEvtDone, resp: &apiResponse{
				reqID: req.reqID, err: "dial tcp: connection refused", elapsed: 40 * time.Millisecond,
			}})
		default:
			dispatch(apiEvent{reqID: req.reqID, kind: apiEvtDone, resp: &apiResponse{
				reqID: req.reqID, status: "200 OK", code: 200, size: 218,
				elapsed: 124 * time.Millisecond,
				body:    "{\n  \"service\": \"orders\",\n  \"status\": \"healthy\",\n  \"region\": \"cn-east-1\",\n  \"dependencies\": {\n    \"database\": \"up\",\n    \"queue\": \"up\"\n  },\n  \"checked_at\": \"2026-11-21T06:59:42Z\"\n}",
				phases:  []phase{{"DNS", 12}, {"TCP", 16}, {"TLS", 25}, {"首字节", 54}, {"响应传输", 17}},
			}})
		}
	}()
	return req.reqID
}

func (m *mockService) CancelAPI(reqID int) {
	m.mu.Lock()
	cancel := m.apiCancels[reqID]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
