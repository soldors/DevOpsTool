package ssh

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

const (
	// defaultRemoteMonitorInterval 是默认轮询间隔。
	defaultRemoteMonitorInterval = 3 * time.Second
	// defaultRemoteMonitorSampleTimeout 是单次采样的超时时间。
	defaultRemoteMonitorSampleTimeout = 3 * time.Second

	remoteMonitorOSLinux   = "linux"
	remoteMonitorOSUnknown = "unknown"

	// 远端命令使用的分段标记。解析时只按整行精确匹配，避免采样数据误伤。
	remoteMonitorUnavailableMarker = "__OPS_REMOTEMON_UNAVAILABLE__"
	remoteMonitorStatMarker        = "__OPS_REMOTEMON_STAT__"
	remoteMonitorMemInfoMarker     = "__OPS_REMOTEMON_MEMINFO__"
	remoteMonitorLoadAvgMarker     = "__OPS_REMOTEMON_LOADAVG__"
	remoteMonitorNetDevMarker      = "__OPS_REMOTEMON_NETDEV__"
	remoteMonitorDfMarker          = "__OPS_REMOTEMON_DF__"
	remoteMonitorDfFailedMarker    = "__OPS_REMOTEMON_DF_FAILED__"

	remoteMonitorSectionStat    = "stat"
	remoteMonitorSectionMemInfo = "meminfo"
	remoteMonitorSectionLoadAvg = "loadavg"
	remoteMonitorSectionNetDev  = "netdev"
	remoteMonitorSectionDf      = "df"

	remoteMonitorReasonNotLinux   = "远端系统不是 Linux，或 /proc 指标不可读"
	remoteMonitorReasonIncomplete = "远端指标输出不完整或无法解析"
	remoteMonitorReasonNoClient   = "SSH 客户端不可用"
	remoteMonitorReasonExecFailed = "远端无法执行指标命令（命令执行可能被禁用）"
	remoteMonitorReasonProbeError = "远端指标采样失败"
	remoteMonitorReasonTimeout    = "远端指标采样超时"
)

// remoteMonitorCommand 是一次采样执行的唯一远端命令。
//
// 只使用 POSIX sh 内建命令读取 /proc，外部工具仅有 df -P /；全程只读，不修改
// 远端状态。通过 sh -c 显式调用 POSIX shell，避免依赖登录 shell 的语法。
const remoteMonitorCommand = "sh -c '" +
	`if [ ! -r /proc/stat ] || [ ! -r /proc/meminfo ] || [ ! -r /proc/loadavg ] || [ ! -r /proc/net/dev ]; then printf "%s\n" ` + remoteMonitorUnavailableMarker + `; exit 0; fi; ` +
	`printf "%s\n" ` + remoteMonitorStatMarker + `; while IFS= read -r line; do printf "%s\n" "$line"; done < /proc/stat; ` +
	`printf "%s\n" ` + remoteMonitorMemInfoMarker + `; while IFS= read -r line; do printf "%s\n" "$line"; done < /proc/meminfo; ` +
	`printf "%s\n" ` + remoteMonitorLoadAvgMarker + `; while IFS= read -r line; do printf "%s\n" "$line"; done < /proc/loadavg; ` +
	`printf "%s\n" ` + remoteMonitorNetDevMarker + `; while IFS= read -r line; do printf "%s\n" "$line"; done < /proc/net/dev; ` +
	`printf "%s\n" ` + remoteMonitorDfMarker + `; df -P / 2>/dev/null || printf "%s\n" ` + remoteMonitorDfFailedMarker +
	"'"

// RemoteMetrics 是一次远端主机指标采样结果。
//
// OSKind 在采样成功时为 "linux"；无法采样时为 "unknown" 并填写 UnavailableReason。
// 首次成功采样没有历史计数可用于差分，CPUPercent 与网络速率为 0。
type RemoteMetrics struct {
	CPUPercent        float64   `json:"cpuPercent"`
	MemUsedBytes      uint64    `json:"memUsedBytes"`
	MemTotalBytes     uint64    `json:"memTotalBytes"`
	Load1             float64   `json:"load1"`
	Load5             float64   `json:"load5"`
	Load15            float64   `json:"load15"`
	DiskUsedPercent   float64   `json:"diskUsedPercent"`
	NetRxBytesPerSec  float64   `json:"netRxBytesPerSec"`
	NetTxBytesPerSec  float64   `json:"netTxBytesPerSec"`
	SampledAt         time.Time `json:"sampledAt"`
	OSKind            string    `json:"osKind"`
	UnavailableReason string    `json:"unavailableReason,omitempty"`
}

// remoteRawSample 是解析后、尚未做差分的原始计数快照。
type remoteRawSample struct {
	at time.Time

	cpuTotal uint64
	cpuIdle  uint64

	memTotalBytes uint64
	memUsedBytes  uint64

	load1  float64
	load5  float64
	load15 float64

	netRxBytes uint64
	netTxBytes uint64

	diskUsedPercent float64
}

// remoteProbeFunc 执行一次远端读取并返回合并后的原始输出。抽成函数字段便于测试
// 注入，不改变真实 SSH 客户端路径。
type remoteProbeFunc func(ctx context.Context) (string, error)

// remoteUnavailableError 表示远端不可继续监控（非 Linux、缺少 /proc、命令执行
// 被禁用等），调用方应发出一次 UnavailableReason 并停止轮询。
type remoteUnavailableError struct {
	reason string
}

func (e *remoteUnavailableError) Error() string { return e.reason }

// RemoteMonitor 以固定间隔通过一个已打开的 SSH 客户端采集远端主机指标。
//
// 每次采样打开独立的短生命周期会话，执行一条只读命令，并在本地解析结果。
// 采样严格单飞：同一时刻最多一个探测在途。Start 启动后台轮询，Stop 停止并
// 等待轮询 goroutine 退出；ctx 取消同样会结束轮询。暂停时不发起探测，恢复后
// 的第一次采样只建立基线（CPU/网络速率为 0）。
type RemoteMonitor struct {
	client        *gossh.Client
	interval      time.Duration
	sampleTimeout time.Duration
	probe         remoteProbeFunc

	mu         sync.Mutex
	flight     chan struct{}
	paused     bool
	pauseEpoch uint64
	running    bool
	cancel     context.CancelFunc
	done       chan struct{}
	prev       *remoteRawSample

	emitting atomic.Bool
}

// NewRemoteMonitor 返回绑定到已打开 SSH 客户端的指标监控器。
// interval <= 0 时使用默认的 3 秒间隔；单次采样超时固定默认为 3 秒。
func NewRemoteMonitor(client *gossh.Client, interval time.Duration) *RemoteMonitor {
	if interval <= 0 {
		interval = defaultRemoteMonitorInterval
	}
	m := &RemoteMonitor{
		client:        client,
		interval:      interval,
		sampleTimeout: defaultRemoteMonitorSampleTimeout,
		flight:        make(chan struct{}, 1),
	}
	m.probe = m.probeRemote
	return m
}

// Start 启动后台轮询并立即进行第一次采样（暂停时跳过）。
//
// emit 在轮询 goroutine 中同步调用；Start 本身不阻塞。ctx 取消或 Stop 调用后
// 轮询 goroutine 退出且不再触发 emit。已在运行时再次调用 Start 为空操作。
// 遇到不可恢复的不可用状态（非 Linux、缺少 /proc、命令执行被禁用等）时发出
// 一次带 UnavailableReason 的结果后自动停止轮询；单次采样超时只发出一次超时
// 结果并继续重试，恢复前不会重复发出。
func (m *RemoteMonitor) Start(ctx context.Context, emit func(RemoteMetrics)) {
	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	m.running = true
	m.prev = nil
	m.cancel = cancel
	m.done = done
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			if m.done == done {
				m.running = false
				m.cancel = nil
				m.prev = nil
			}
			m.mu.Unlock()
			cancel()
			close(done)
		}()
		m.poll(loopCtx, emit)
	}()
}

// Stop 停止轮询并等待后台 goroutine 退出；幂等，未启动时安全。
//
// 在 emit 回调内调用 Stop 时只取消轮询而不等待自身，避免自锁。其他情况下若
// 回调恰好正在执行，也按同一方式避免阻塞，goroutine 会在回调返回后立即退出。
func (m *RemoteMonitor) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	done := m.done
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return
	}
	if m.emitting.Load() {
		return
	}
	<-done
}

// SetPaused 设置暂停状态。暂停期间轮询跳过采样且不触发 emit；切换暂停状态会
// 清空历史计数基线，恢复后的第一次成功采样 CPUPercent 与网络速率为 0。显式
// 调用 SampleOnce 不受暂停影响。
func (m *RemoteMonitor) SetPaused(paused bool) {
	m.mu.Lock()
	if m.paused != paused {
		m.paused = paused
		m.pauseEpoch++
		m.prev = nil
	}
	m.mu.Unlock()
}

// SampleOnce 立即执行一次采样。并发调用会被串行化，同一时刻最多一个探测在途；
// 等待期间遵守 ctx 取消。单次探测有独立超时（默认 3 秒）。
//
// 返回值语义：
//   - 成功：OSKind 为 "linux"，UnavailableReason 为空；
//   - 不可用（非 Linux、缺少 /proc、命令执行被禁用、远端执行失败、输出不完整）：
//     返回已填写 UnavailableReason 的指标与 nil 错误，调用方应停止后续轮询；
//   - ctx 取消或单次探测超时：返回错误（context.Canceled / context.DeadlineExceeded）。
func (m *RemoteMonitor) SampleOnce(ctx context.Context) (RemoteMetrics, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	probe := m.probe
	epoch := m.pauseEpoch
	timeout := m.sampleTimeout
	m.mu.Unlock()
	if timeout <= 0 {
		timeout = defaultRemoteMonitorSampleTimeout
	}
	if probe == nil {
		probe = m.probeRemote
	}

	sampleCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return RemoteMetrics{SampledAt: time.Now(), OSKind: remoteMonitorOSUnknown}, err
	}

	// 通道打开本身不支持 context。直到它真正退出前保留单飞令牌。
	flight := m.flightSemaphore()
	select {
	case flight <- struct{}{}:
	case <-sampleCtx.Done():
		return RemoteMetrics{SampledAt: time.Now()}, sampleCtx.Err()
	}
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := probe(sampleCtx)
		<-flight
		done <- result{out, err}
	}()
	var out string
	var err error
	select {
	case r := <-done:
		out, err = r.out, r.err
	case <-sampleCtx.Done():
		err = sampleCtx.Err()
	}
	if sampleCtx.Err() != nil {
		err = sampleCtx.Err()
	}
	if err != nil {
		if cerr := sampleCtx.Err(); cerr != nil {
			m.clearPrevious()
			return RemoteMetrics{SampledAt: time.Now(), OSKind: remoteMonitorOSUnknown}, cerr
		}
		m.clearPrevious()
		var unavailable *remoteUnavailableError
		if errors.As(err, &unavailable) {
			return unavailableRemoteMetrics(unavailable.reason, time.Now()), nil
		}
		return unavailableRemoteMetrics(remoteMonitorReasonProbeError+": "+err.Error(), time.Now()), nil
	}
	if cerr := sampleCtx.Err(); cerr != nil {
		m.clearPrevious()
		return RemoteMetrics{SampledAt: time.Now(), OSKind: remoteMonitorOSUnknown}, cerr
	}

	now := time.Now()
	raw, reason := parseRemoteMonitorOutput(out, now)
	if reason != "" {
		m.clearPrevious()
		return unavailableRemoteMetrics(reason, now), nil
	}

	m.mu.Lock()
	prev := m.prev
	if m.pauseEpoch != epoch {
		// 采样在途期间发生过暂停/恢复，旧基线已失效，本次只建立新基线。
		prev = nil
	}
	m.prev = &raw
	m.mu.Unlock()
	return deriveRemoteMetrics(prev, &raw), nil
}

// poll 是后台轮询主循环。
func (m *RemoteMonitor) poll(ctx context.Context, emit func(RemoteMetrics)) {
	interval := m.interval
	if interval <= 0 {
		interval = defaultRemoteMonitorInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	first := true
	outageReported := false
	lastReason := ""
	for {
		if !first {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
		first = false
		if ctx.Err() != nil {
			return
		}
		if m.isPaused() {
			// 暂停期间丢弃旧基线，恢复后第一帧不产生跨越暂停期的平均速率。
			m.clearPrevious()
			continue
		}
		if !m.sampleAndEmit(ctx, emit, &outageReported, &lastReason) {
			return
		}
	}
}

// sampleAndEmit 执行一次采样并发布结果。返回 false 表示轮询应结束。
func (m *RemoteMonitor) sampleAndEmit(ctx context.Context, emit func(RemoteMetrics), outageReported *bool, lastReason *string) bool {
	metrics, err := m.SampleOnce(ctx)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		// 父 ctx 仍有效却返回错误，说明是单次采样超时：发一次不可用提示后继续
		// 重试，恢复前不重复发出，避免刷屏。
		reason := remoteMonitorReasonTimeout
		if !*outageReported || *lastReason != reason {
			m.emit(emit, unavailableRemoteMetrics(reason, time.Now()))
		}
		*outageReported = true
		*lastReason = reason
		return true
	}
	if metrics.UnavailableReason != "" {
		if !*outageReported || *lastReason != metrics.UnavailableReason {
			m.emit(emit, metrics)
		}
		*outageReported = true
		*lastReason = metrics.UnavailableReason
		// 不可用状态自动结束轮询，不再产生重复错误。
		return false
	}
	*outageReported = false
	*lastReason = ""
	m.emit(emit, metrics)
	return true
}

// emit 在轮询 goroutine 中调用回调，并标记回调执行窗口供 Stop 避免自锁。
func (m *RemoteMonitor) emit(emit func(RemoteMetrics), metrics RemoteMetrics) {
	if emit == nil {
		return
	}
	m.emitting.Store(true)
	defer m.emitting.Store(false)
	emit(metrics)
}

// probeRemote 打开独立短生命周期会话，执行一条只读命令并读取完整输出。
func (m *RemoteMonitor) probeRemote(ctx context.Context) (string, error) {
	client := m.client
	if client == nil {
		return "", &remoteUnavailableError{reason: remoteMonitorReasonNoClient}
	}
	sess, err := client.NewSession()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", &remoteUnavailableError{reason: remoteMonitorReasonExecFailed + ": " + err.Error()}
	}
	defer func() { _ = sess.Close() }()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	// 上下文取消/超时时关闭会话，使阻塞中的 Output 返回；等待回调退出后再关闭，
	// 避免并发关闭会话。
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = sess.Close()
		close(closed)
	})
	var out monitorOutput
	sess.Stdout = &out
	err = sess.Run(remoteMonitorCommand)
	if !stop() {
		<-closed
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", &remoteUnavailableError{reason: remoteMonitorReasonExecFailed + ": " + err.Error()}
	}
	return out.String(), nil
}

// flightSemaphore 返回单飞信号量（容量 1）。
func (m *RemoteMonitor) flightSemaphore() chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.flight == nil {
		m.flight = make(chan struct{}, 1)
	}
	return m.flight
}

func (m *RemoteMonitor) isPaused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

func (m *RemoteMonitor) clearPrevious() {
	m.mu.Lock()
	m.prev = nil
	m.mu.Unlock()
}

// unavailableRemoteMetrics 构造不可用结果。
func unavailableRemoteMetrics(reason string, at time.Time) RemoteMetrics {
	return RemoteMetrics{
		SampledAt:         at,
		OSKind:            remoteMonitorOSUnknown,
		UnavailableReason: reason,
	}
}

// parseRemoteMonitorOutput 解析合并命令的输出并生成原始计数快照。
// 返回的 reason 非空表示远端不可用或输出不完整/无法解析；此时快照无意义。
func parseRemoteMonitorOutput(raw string, at time.Time) (remoteRawSample, string) {
	var sample remoteRawSample
	sample.at = at

	sections, unavailable := splitRemoteMonitorSections(raw)
	if unavailable {
		return sample, remoteMonitorReasonNotLinux
	}

	statText, ok := sections[remoteMonitorSectionStat]
	if !ok || strings.TrimSpace(statText) == "" {
		return sample, remoteMonitorReasonIncomplete
	}
	memText, ok := sections[remoteMonitorSectionMemInfo]
	if !ok || strings.TrimSpace(memText) == "" {
		return sample, remoteMonitorReasonIncomplete
	}
	loadText, ok := sections[remoteMonitorSectionLoadAvg]
	if !ok || strings.TrimSpace(loadText) == "" {
		return sample, remoteMonitorReasonIncomplete
	}
	netText, ok := sections[remoteMonitorSectionNetDev]
	if !ok || strings.TrimSpace(netText) == "" {
		return sample, remoteMonitorReasonIncomplete
	}
	dfText, ok := sections[remoteMonitorSectionDf]
	if !ok {
		return sample, remoteMonitorReasonIncomplete
	}

	cpuTotal, cpuIdle, ok := parseRemoteCPUStat(statText)
	if !ok {
		return sample, remoteMonitorReasonIncomplete
	}
	memUsed, memTotal, ok := parseRemoteMemInfo(memText)
	if !ok {
		return sample, remoteMonitorReasonIncomplete
	}
	load1, load5, load15, ok := parseRemoteLoadAvg(loadText)
	if !ok {
		return sample, remoteMonitorReasonIncomplete
	}
	netRx, netTx, ok := parseRemoteNetDev(netText)
	if !ok {
		return sample, remoteMonitorReasonIncomplete
	}
	// df 解析失败不影响其余指标：保留 0 值，避免仅因磁盘工具异常而判定整机不可用。
	diskPercent, _ := parseRemoteDfPercent(dfText)

	sample.cpuTotal = cpuTotal
	sample.cpuIdle = cpuIdle
	sample.memTotalBytes = memTotal
	sample.memUsedBytes = memUsed
	sample.load1 = load1
	sample.load5 = load5
	sample.load15 = load15
	sample.netRxBytes = netRx
	sample.netTxBytes = netTx
	sample.diskUsedPercent = diskPercent
	return sample, ""
}

// splitRemoteMonitorSections 按整行标记切分输出。unavailable 为 true 表示远端
// 主动报告 /proc 不可用（非 Linux 或受限环境）。
func splitRemoteMonitorSections(raw string) (map[string]string, bool) {
	markers := map[string]string{
		remoteMonitorStatMarker:    remoteMonitorSectionStat,
		remoteMonitorMemInfoMarker: remoteMonitorSectionMemInfo,
		remoteMonitorLoadAvgMarker: remoteMonitorSectionLoadAvg,
		remoteMonitorNetDevMarker:  remoteMonitorSectionNetDev,
		remoteMonitorDfMarker:      remoteMonitorSectionDf,
	}
	sections := make(map[string]string, len(markers))
	unavailable := false
	current := ""
	var body strings.Builder
	flush := func() {
		if current == "" {
			return
		}
		sections[current] = body.String()
		body.Reset()
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == remoteMonitorUnavailableMarker {
			unavailable = true
			continue
		}
		if name, ok := markers[trimmed]; ok {
			flush()
			current = name
			continue
		}
		if current != "" {
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}
	flush()
	return sections, unavailable
}

// parseRemoteCPUStat 解析 /proc/stat 的首个聚合 cpu 行。
//
// total 为 user+nice+system+idle+iowait+irq+softirq+steal，idle 为 idle+iowait。
// guest/guest_nice 已计入 user/nice，不重复累加。
func parseRemoteCPUStat(text string) (total, idle uint64, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		// 最多取到 steal（fields[8]）；更靠后的 guest/guest_nice 不参与 total。
		limit := len(fields)
		if limit > 9 {
			limit = 9
		}
		nums := make([]uint64, 0, limit-1)
		for i := 1; i < limit; i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return 0, 0, false
			}
			nums = append(nums, v)
		}
		for _, v := range nums {
			total += v
		}
		idle = nums[3]
		if len(nums) > 4 {
			idle += nums[4]
		}
		return total, idle, true
	}
	return 0, 0, false
}

// parseRemoteMemInfo 解析 /proc/meminfo，优先 MemAvailable，缺失时回退 MemFree。
func parseRemoteMemInfo(text string) (used, total uint64, ok bool) {
	var totalKb, availableKb, freeKb uint64
	var hasTotal, hasAvailable, hasFree bool
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		fields := strings.Fields(line[colon+1:])
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			totalKb, hasTotal = v, true
		case "MemAvailable":
			availableKb, hasAvailable = v, true
		case "MemFree":
			freeKb, hasFree = v, true
		}
	}
	if !hasTotal || totalKb == 0 || (!hasAvailable && !hasFree) {
		return 0, 0, false
	}
	available := availableKb
	if !hasAvailable {
		available = freeKb
	}
	if available > totalKb {
		available = totalKb
	}
	total = totalKb * 1024
	used = (totalKb - available) * 1024
	return used, total, true
}

// parseRemoteLoadAvg 解析 /proc/loadavg 的前三个负载值。
func parseRemoteLoadAvg(text string) (load1, load5, load15 float64, ok bool) {
	fields := strings.Fields(text)
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	values := make([]float64, 3)
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, 0, 0, false
		}
		values[i] = v
	}
	return values[0], values[1], values[2], true
}

// parseRemoteNetDev 汇总 /proc/net/dev 中除 lo 外所有接口的累计收发字节数。
// 若输出中没有任何有效接口行则返回 ok=false。
func parseRemoteNetDev(text string) (rxBytes, txBytes uint64, ok bool) {
	seen := false
	for _, line := range strings.Split(text, "\n") {
		idx := strings.LastIndexByte(line, ':')
		if idx < 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		if name == "" {
			continue
		}
		fields := strings.Fields(line[idx+1:])
		if len(fields) < 16 {
			continue
		}
		rx, rxErr := strconv.ParseUint(fields[0], 10, 64)
		tx, txErr := strconv.ParseUint(fields[8], 10, 64)
		if rxErr != nil || txErr != nil {
			continue
		}
		if name != "lo" {
			rxBytes += rx
			txBytes += tx
		}
		seen = true
	}
	return rxBytes, txBytes, seen
}

// parseRemoteDfPercent 解析 df -P / 输出，优先使用 Capacity 列，缺失或非百分比
// 时按 Used/(Used+Available) 回退计算。多行时取最后一条有效数据行。
func parseRemoteDfPercent(text string) (percent float64, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if _, err := strconv.ParseUint(fields[1], 10, 64); err != nil {
			continue
		}
		used, usedErr := strconv.ParseUint(fields[2], 10, 64)
		if usedErr != nil {
			continue
		}
		available, availErr := strconv.ParseUint(fields[3], 10, 64)
		if availErr != nil {
			continue
		}
		if raw := strings.TrimSpace(fields[4]); strings.HasSuffix(raw, "%") {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64); err == nil {
				percent, ok = clampRemotePercent(v), true
				continue
			}
		}
		if used+available > 0 {
			percent = float64(used) * 100 / float64(used+available)
			ok = true
		}
	}
	return percent, ok
}

// deriveRemoteMetrics 用前后两帧原始计数差分生成对外指标。
// prev 为 nil（首次采样或基线被重置）时 CPU 与网络速率均为 0。
func deriveRemoteMetrics(prev, cur *remoteRawSample) RemoteMetrics {
	if cur == nil {
		return RemoteMetrics{}
	}
	metrics := RemoteMetrics{
		MemUsedBytes:    cur.memUsedBytes,
		MemTotalBytes:   cur.memTotalBytes,
		Load1:           cur.load1,
		Load5:           cur.load5,
		Load15:          cur.load15,
		DiskUsedPercent: cur.diskUsedPercent,
		SampledAt:       cur.at,
		OSKind:          remoteMonitorOSLinux,
	}
	if prev == nil {
		return metrics
	}

	totalDelta := remoteCounterDelta(prev.cpuTotal, cur.cpuTotal)
	idleDelta := remoteCounterDelta(prev.cpuIdle, cur.cpuIdle)
	if totalDelta > 0 {
		if idleDelta > totalDelta {
			idleDelta = totalDelta
		}
		metrics.CPUPercent = clampRemotePercent(float64(totalDelta-idleDelta) * 100 / float64(totalDelta))
	}

	if elapsed := cur.at.Sub(prev.at).Seconds(); elapsed > 0 {
		metrics.NetRxBytesPerSec = float64(remoteCounterDelta(prev.netRxBytes, cur.netRxBytes)) / elapsed
		metrics.NetTxBytesPerSec = float64(remoteCounterDelta(prev.netTxBytes, cur.netTxBytes)) / elapsed
	}
	return metrics
}

// remoteCounterDelta 计算单调计数器增量；计数器回绕/重置时按 0 处理。
func remoteCounterDelta(prev, cur uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}

func clampRemotePercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// 保持排空 SSH 输出，但限制单次采样的内存占用。
type monitorOutput struct {
	b        strings.Builder
	overflow bool
}

func (w *monitorOutput) Write(p []byte) (int, error) {
	if w.overflow || len(p) > (256<<10)-w.b.Len() {
		w.overflow = true
		return len(p), nil
	}
	return w.b.Write(p)
}
func (w *monitorOutput) String() string {
	if w.overflow {
		return ""
	}
	return w.b.String()
}
