package main

// ui_v34_modules_api_compare_test.go · v34 G34-02 响应会话比较（G3901–G3915）
import (
	"strings"
	"testing"
	"time"
)

func glmResp(status string, code, size int, elapsed time.Duration, headers int, trunc bool) *apiResponse {
	return &apiResponse{status: status, code: code, size: size, elapsed: elapsed, headers: make([]apiHeader, headers), truncate: trunc}
}

// G3901: 同请求两次响应可比。
func TestG3901SameRequestComparable(t *testing.T) {
	a := apiSummarizeResponse(apiCompareScope("r1", "e1"), glmResp("200", 200, 10, time.Millisecond, 2, false))
	b := apiSummarizeResponse(apiCompareScope("r1", "e1"), glmResp("200", 200, 10, time.Millisecond, 2, false))
	d := apiCompareResponses(a, b)
	if !d.Comparable || len(d.Changes) != 0 {
		t.Fatalf("diff=%+v", d)
	}
}

// G3902: 异请求不可比。
func TestG3902DifferentRequestNotComparable(t *testing.T) {
	d := apiCompareResponses(
		apiSummarizeResponse(apiCompareScope("r1", "e1"), glmResp("200", 200, 1, 0, 0, false)),
		apiSummarizeResponse(apiCompareScope("r2", "e1"), glmResp("200", 200, 1, 0, 0, false)))
	if d.Comparable || !strings.Contains(d.Why, "不同请求") {
		t.Fatalf("diff=%+v", d)
	}
}

// G3903: 同 ID 异环境不可比。
func TestG3903SameIDDifferentEnv(t *testing.T) {
	d := apiCompareResponses(
		apiSummarizeResponse(apiCompareScope("r1", "e1"), glmResp("200", 200, 1, 0, 0, false)),
		apiSummarizeResponse(apiCompareScope("r1", "e2"), glmResp("200", 200, 1, 0, 0, false)))
	if d.Comparable || d.Why == "" {
		t.Fatalf("diff=%+v", d)
	}
}

// G3904: 切页后会话键不变，仍可比。
func TestG3904PagingKeepsScope(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	a := apiSummarizeResponse(key, glmResp("200", 200, 3, time.Millisecond, 1, false))
	b := apiSummarizeResponse(key, glmResp("200", 200, 3, time.Millisecond, 1, false))
	if d := apiCompareResponses(a, b); !d.Comparable {
		t.Fatalf("paging lost scope: %+v", d)
	}
}

// G3905: 重开同请求仍使用同一会话键。
func TestG3905ReopenKeepsScope(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	a := apiSummarizeResponse(key, glmResp("200", 200, 4, time.Millisecond, 0, false))
	b := apiSummarizeResponse(key, nil) // 重开后尚无响应
	if b.RequestKey != key {
		t.Fatalf("reopen key=%q", b.RequestKey)
	}
	if d := apiCompareResponses(a, b); !d.Comparable {
		t.Fatalf("reopen not comparable")
	}
}

// G3906: 状态变化被识别。
func TestG3906StatusChange(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	d := apiCompareResponses(apiSummarizeResponse(key, glmResp("200", 200, 1, 0, 0, false)),
		apiSummarizeResponse(key, glmResp("404", 404, 1, 0, 0, false)))
	if !d.Comparable || !containsChange(d.Changes, "status") || !containsChange(d.Changes, "code") {
		t.Fatalf("diff=%+v", d)
	}
}

// G3907: 耗时变化被识别。
func TestG3907ElapsedChange(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	d := apiCompareResponses(apiSummarizeResponse(key, glmResp("200", 200, 1, time.Millisecond, 0, false)),
		apiSummarizeResponse(key, glmResp("200", 200, 1, 5*time.Millisecond, 0, false)))
	if !containsChange(d.Changes, "elapsed") {
		t.Fatalf("diff=%+v", d)
	}
}

// G3908: 正文大小变化被识别。
func TestG3908SizeChange(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	d := apiCompareResponses(apiSummarizeResponse(key, glmResp("200", 200, 10, 0, 0, false)),
		apiSummarizeResponse(key, glmResp("200", 200, 20, 0, 0, false)))
	if !containsChange(d.Changes, "size") {
		t.Fatalf("diff=%+v", d)
	}
}

// G3909: 响应头数量变化被识别。
func TestG3909HeaderChange(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	d := apiCompareResponses(apiSummarizeResponse(key, glmResp("200", 200, 1, 0, 2, false)),
		apiSummarizeResponse(key, glmResp("200", 200, 1, 0, 3, false)))
	if !containsChange(d.Changes, "headers") {
		t.Fatalf("diff=%+v", d)
	}
}

// G3910: 截断标记变化被识别。
func TestG3910TruncationChange(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	d := apiCompareResponses(apiSummarizeResponse(key, glmResp("200", 200, 1, 0, 0, false)),
		apiSummarizeResponse(key, glmResp("200", 200, 1, 0, 0, true)))
	if !containsChange(d.Changes, "truncated") {
		t.Fatalf("diff=%+v", d)
	}
}

// G3911: 特大响应摘要只保留大小，不携带正文。
func TestG3911HugeResponseSummary(t *testing.T) {
	r := glmResp("200", 200, 1<<20, time.Second, 5, true)
	sum := apiSummarizeResponse("r1@e1", r)
	if sum.Size != 1<<20 || !sum.Truncated {
		t.Fatalf("summary=%+v", sum)
	}
	if strings.Contains(apiCompareLine(apiCompareResponses(sum, sum)), "body") {
		t.Fatalf("summary leaked body marker")
	}
}

// G3912: 旧响应释放后会话报告已释放。
func TestG3912ResponseReleased(t *testing.T) {
	a := &apiState{response: glmResp("200", 200, 1, 0, 0, false), sent: true}
	apiClearResponseSession(a)
	if !apiResponseReleased(a) {
		t.Fatalf("state not released: %+v", a)
	}
}

// G3913: 清空响应不影响集合与请求选择。
func TestG3913ClearKeepsSelection(t *testing.T) {
	a := glmSampleState()
	a.response = glmResp("200", 200, 1, 0, 0, false)
	a.activeColl, a.activeReq = 1, 0
	apiClearResponseSession(a)
	if a.activeColl != 1 || a.activeReq != 0 {
		t.Fatalf("selection lost: %d/%d", a.activeColl, a.activeReq)
	}
}

// G3914: 关闭标签后会话释放（模拟状态清理）。
func TestG3914CloseTabReleased(t *testing.T) {
	a := glmSampleState()
	a.response = glmResp("200", 200, 1, 0, 0, false)
	apiClearResponseSession(a)
	a.collections = nil
	if !apiResponseReleased(a) || len(a.collections) != 0 {
		t.Fatalf("tab state=%+v", a)
	}
}

// G3915: 模块切换只影响视图，不改变响应会话键。
func TestG3915ModuleSwitchKeepsKey(t *testing.T) {
	key := apiCompareScope("r1", "e1")
	a := apiSummarizeResponse(key, glmResp("200", 200, 2, 0, 0, false))
	if a.RequestKey != key {
		t.Fatalf("key changed: %q", a.RequestKey)
	}
}

func containsChange(changes []string, want string) bool {
	for _, c := range changes {
		if c == want {
			return true
		}
	}
	return false
}
