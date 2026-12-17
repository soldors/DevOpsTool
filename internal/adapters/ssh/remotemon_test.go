package ssh

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const remoteMonitorTestDf40 = "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 100000 40000 60000 40% /\n"

func remoteMonitorTestJoin(body string) string {
	if !strings.HasSuffix(body, "\n") {
		return body + "\n"
	}
	return body
}

// remoteMonitorTestOutput 按真实命令输出的线格式（字面量标记）拼装模拟输出。
func remoteMonitorTestOutput(stat, mem, load, net, df string) string {
	return "__OPS_REMOTEMON_STAT__\n" + remoteMonitorTestJoin(stat) +
		"__OPS_REMOTEMON_MEMINFO__\n" + remoteMonitorTestJoin(mem) +
		"__OPS_REMOTEMON_LOADAVG__\n" + remoteMonitorTestJoin(load) +
		"__OPS_REMOTEMON_NETDEV__\n" + remoteMonitorTestJoin(net) +
		"__OPS_REMOTEMON_DF__\n" + remoteMonitorTestJoin(df)
}

func remoteMonitorTestStat(user, nice, system, idle, iowait uint64) string {
	return fmt.Sprintf("cpu  %d %d %d %d %d 0 0 0 0 0\ncpu0 %d %d %d %d %d 0 0 0 0 0\n",
		user, nice, system, idle, iowait, user, nice, system, idle, iowait)
}

func remoteMonitorTestMem(totalKb, availKb uint64) string {
	return fmt.Sprintf("MemTotal:       %d kB\nMemFree:         1000000 kB\nMemAvailable:   %d kB\nBuffers: 1 kB\n", totalKb, availKb)
}

func remoteMonitorTestNet(loRx, loTx, rx, tx uint64) string {
	return fmt.Sprintf("Inter-|   Receive                                                |  Transmit\n"+
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n"+
		"    lo: %d 10 0 0 0 0 0 0 %d 10 0 0 0 0 0 0\n"+
		"  eth0: %d 20 0 0 0 0 0 0 %d 20 0 0 0 0 0 0\n",
		loRx, loTx, rx, tx)
}

// remoteMonitorTestFrame1/2 构成两帧：CPU 总增量 300、空闲增量 150（50%），
// eth0 收发分别增加 2048/4096 字节，lo 的变化必须被忽略。
func remoteMonitorTestFrame1() string {
	return remoteMonitorTestOutput(
		remoteMonitorTestStat(100, 0, 50, 850, 0),
		remoteMonitorTestMem(16384000, 8192000),
		"0.50 0.40 0.30 1/123 4567\n",
		remoteMonitorTestNet(5000, 5000, 1000000, 2000000),
		remoteMonitorTestDf40,
	)
}

func remoteMonitorTestFrame2() string {
	return remoteMonitorTestOutput(
		remoteMonitorTestStat(200, 0, 100, 1000, 0),
		remoteMonitorTestMem(16384000, 8192000),
		"0.75 0.45 0.35 2/123 4568\n",
		remoteMonitorTestNet(15000, 15000, 1002048, 2004096),
		remoteMonitorTestDf40,
	)
}

func TestRemoteMonitorCommandShape(t *testing.T) {
	cmd := remoteMonitorCommand
	if !strings.HasPrefix(cmd, "sh -c '") || !strings.HasSuffix(cmd, "'") {
		t.Fatalf("command must be a single sh -c script: %q", cmd)
	}
	if strings.Count(cmd, "'") != 2 {
		t.Fatalf("command contains unexpected single quotes: %q", cmd)
	}
	if strings.Count(cmd, "df -P /") != 1 {
		t.Fatalf("expected exactly one df -P / invocation, got %d", strings.Count(cmd, "df -P /"))
	}
	for _, want := range []string{
		"/proc/stat", "/proc/meminfo", "/proc/loadavg", "/proc/net/dev",
		remoteMonitorUnavailableMarker,
		remoteMonitorStatMarker,
		remoteMonitorMemInfoMarker,
		remoteMonitorLoadAvgMarker,
		remoteMonitorNetDevMarker,
		remoteMonitorDfMarker,
		remoteMonitorDfFailedMarker,
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command missing %q", want)
		}
	}
}

func TestRemoteMonitorTwoFrameRates(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	firstRaw, reason := parseRemoteMonitorOutput(remoteMonitorTestFrame1(), t0)
	if reason != "" {
		t.Fatalf("frame 1 parse unavailable: %s", reason)
	}
	secondRaw, reason := parseRemoteMonitorOutput(remoteMonitorTestFrame2(), t0.Add(2*time.Second))
	if reason != "" {
		t.Fatalf("frame 2 parse unavailable: %s", reason)
	}

	first := deriveRemoteMetrics(nil, &firstRaw)
	if first.CPUPercent != 0 || first.NetRxBytesPerSec != 0 || first.NetTxBytesPerSec != 0 {
		t.Fatalf("first sample must be a zero-rate baseline, got %+v", first)
	}
	if first.OSKind != "linux" {
		t.Fatalf("OSKind = %q, want linux", first.OSKind)
	}

	second := deriveRemoteMetrics(&firstRaw, &secondRaw)
	if second.CPUPercent != 50 {
		t.Errorf("CPUPercent = %v, want 50", second.CPUPercent)
	}
	if second.NetRxBytesPerSec != 1024 {
		t.Errorf("NetRxBytesPerSec = %v, want 1024", second.NetRxBytesPerSec)
	}
	if second.NetTxBytesPerSec != 2048 {
		t.Errorf("NetTxBytesPerSec = %v, want 2048", second.NetTxBytesPerSec)
	}
	if !second.SampledAt.Equal(t0.Add(2 * time.Second)) {
		t.Errorf("SampledAt = %v, want %v", second.SampledAt, t0.Add(2*time.Second))
	}
}

func TestRemoteMonitorParseMemLoadDisk(t *testing.T) {
	raw := remoteMonitorTestOutput(
		remoteMonitorTestStat(100, 0, 50, 850, 0),
		remoteMonitorTestMem(16384000, 8192000),
		"0.50 0.40 0.30 1/123 4567\n",
		remoteMonitorTestNet(5000, 5000, 1000000, 2000000),
		remoteMonitorTestDf40,
	)
	sample, reason := parseRemoteMonitorOutput(raw, time.Unix(1700000000, 0))
	if reason != "" {
		t.Fatalf("unexpected unavailable reason: %s", reason)
	}
	metrics := deriveRemoteMetrics(nil, &sample)
	if metrics.MemTotalBytes != uint64(16384000)*1024 {
		t.Errorf("MemTotalBytes = %d, want %d", metrics.MemTotalBytes, uint64(16384000)*1024)
	}
	if metrics.MemUsedBytes != uint64(16384000-8192000)*1024 {
		t.Errorf("MemUsedBytes = %d, want %d", metrics.MemUsedBytes, uint64(16384000-8192000)*1024)
	}
	if metrics.Load1 != 0.50 || metrics.Load5 != 0.40 || metrics.Load15 != 0.30 {
		t.Errorf("load = %v/%v/%v, want 0.50/0.40/0.30", metrics.Load1, metrics.Load5, metrics.Load15)
	}
	if metrics.DiskUsedPercent != 40 {
		t.Errorf("DiskUsedPercent = %v, want 40", metrics.DiskUsedPercent)
	}

	// MemAvailable 缺失时回退 MemFree。
	used, total, ok := parseRemoteMemInfo("MemTotal: 2048 kB\nMemFree: 512 kB\n")
	if !ok || total != 2048*1024 || used != (2048-512)*1024 {
		t.Errorf("MemFree fallback = used %d total %d ok %v, want %d/%d", used, total, ok, (2048-512)*1024, 2048*1024)
	}
	// 没有总内存或可用量时解析失败。
	if _, _, ok := parseRemoteMemInfo("MemTotal: 0 kB\nMemAvailable: 10 kB\n"); ok {
		t.Error("zero MemTotal must not parse")
	}
	if _, _, ok := parseRemoteMemInfo("MemTotal: 1024 kB\n"); ok {
		t.Error("missing MemAvailable/MemFree must not parse")
	}

	// Capacity 列不可用时按块数回退。
	dfFallback := "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 100 30 70 - /\n"
	percent, ok := parseRemoteDfPercent(dfFallback)
	if !ok || percent != 30 {
		t.Errorf("df block fallback = %v/%v, want 30/true", percent, ok)
	}
	// df 失败只影响磁盘值，不把整机判为不可用。
	rawNoDf := remoteMonitorTestOutput(
		remoteMonitorTestStat(100, 0, 50, 850, 0),
		remoteMonitorTestMem(16384000, 8192000),
		"0.50 0.40 0.30 1/123 4567\n",
		remoteMonitorTestNet(5000, 5000, 1000000, 2000000),
		"__OPS_REMOTEMON_DF_FAILED__\n",
	)
	sampleNoDf, reason := parseRemoteMonitorOutput(rawNoDf, time.Unix(1700000000, 0))
	if reason != "" {
		t.Fatalf("df failure must not mark sample unavailable: %s", reason)
	}
	if sampleNoDf.diskUsedPercent != 0 {
		t.Errorf("disk percent = %v after df failure, want 0", sampleNoDf.diskUsedPercent)
	}
}

func TestRemoteMonitorUnavailableDetection(t *testing.T) {
	t.Run("non-linux-output", func(t *testing.T) {
		if _, reason := parseRemoteMonitorOutput("__OPS_REMOTEMON_UNAVAILABLE__\n", time.Now()); reason == "" {
			t.Fatal("non-Linux marker must produce an unavailable reason")
		}
		if _, reason := parseRemoteMonitorOutput("", time.Now()); reason == "" {
			t.Fatal("empty/incomplete output must produce an unavailable reason")
		}
		truncated := remoteMonitorTestOutput(
			remoteMonitorTestStat(1, 0, 1, 1, 0),
			remoteMonitorTestMem(1024, 512),
			"0.1 0.1 0.1 1/1 1\n",
			remoteMonitorTestNet(1, 1, 1, 1),
			remoteMonitorTestDf40,
		)
		truncated = strings.Split(truncated, "__OPS_REMOTEMON_DF__")[0]
		if _, reason := parseRemoteMonitorOutput(truncated, time.Now()); reason == "" {
			t.Fatal("truncated output must produce an unavailable reason")
		}
	})

	t.Run("exec-disabled-error", func(t *testing.T) {
		m := NewRemoteMonitor(nil, 10*time.Millisecond)
		m.probe = func(ctx context.Context) (string, error) {
			return "", errors.New("ssh: exec request failed")
		}
		metrics, err := m.SampleOnce(context.Background())
		if err != nil {
			t.Fatalf("SampleOnce error = %v, want nil with UnavailableReason", err)
		}
		if metrics.UnavailableReason == "" {
			t.Fatal("exec failure must surface as UnavailableReason")
		}
		if metrics.OSKind != "unknown" {
			t.Fatalf("OSKind = %q, want unknown", metrics.OSKind)
		}
	})

	t.Run("poll-stops-after-unavailable", func(t *testing.T) {
		cases := []struct {
			name  string
			probe remoteProbeFunc
		}{
			{
				name: "non-linux",
				probe: func(ctx context.Context) (string, error) {
					return "__OPS_REMOTEMON_UNAVAILABLE__\n", nil
				},
			},
			{
				name: "exec-disabled",
				probe: func(ctx context.Context) (string, error) {
					return "", errors.New("ssh: exec request failed")
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				m := NewRemoteMonitor(nil, 5*time.Millisecond)
				var calls atomic.Int32
				m.probe = func(ctx context.Context) (string, error) {
					calls.Add(1)
					return tc.probe(ctx)
				}
				emitted := make(chan RemoteMetrics, 4)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				m.Start(ctx, func(metrics RemoteMetrics) { emitted <- metrics })

				var first RemoteMetrics
				select {
				case first = <-emitted:
				case <-time.After(2 * time.Second):
					t.Fatal("no metrics emitted")
				}
				if first.UnavailableReason == "" {
					t.Fatalf("first emit must carry UnavailableReason, got %+v", first)
				}
				// 若轮询未自动停止，5ms 间隔会在窗口内产生更多探测与结果。
				time.Sleep(80 * time.Millisecond)
				if got := calls.Load(); got != 1 {
					t.Fatalf("probe called %d times after unavailable, want exactly 1", got)
				}
				select {
				case extra := <-emitted:
					t.Fatalf("unexpected extra emit after unavailable: %+v", extra)
				default:
				}
				m.Stop()
			})
		}
	})
}

func TestRemoteMonitorNilClientUnavailable(t *testing.T) {
	m := NewRemoteMonitor(nil, time.Second)
	metrics, err := m.SampleOnce(context.Background())
	if err != nil {
		t.Fatalf("SampleOnce error = %v, want nil with UnavailableReason", err)
	}
	if metrics.UnavailableReason == "" {
		t.Fatal("nil SSH client must surface as UnavailableReason")
	}
}

func TestRemoteMonitorSampleOnceFirstFrameBaseline(t *testing.T) {
	frames := []string{remoteMonitorTestFrame1(), remoteMonitorTestFrame2()}
	var index atomic.Int32
	m := NewRemoteMonitor(nil, time.Second)
	m.probe = func(ctx context.Context) (string, error) {
		i := int(index.Add(1)) - 1
		if i >= len(frames) {
			i = len(frames) - 1
		}
		return frames[i], nil
	}

	first, err := m.SampleOnce(context.Background())
	if err != nil {
		t.Fatalf("first SampleOnce error = %v", err)
	}
	if first.UnavailableReason != "" {
		t.Fatalf("first sample unavailable: %s", first.UnavailableReason)
	}
	if first.CPUPercent != 0 || first.NetRxBytesPerSec != 0 || first.NetTxBytesPerSec != 0 {
		t.Fatalf("first sample must have zero rates, got %+v", first)
	}

	// 网络速率按两帧时间戳差分，确保第二次采样的经过时间大于 0。
	time.Sleep(5 * time.Millisecond)
	second, err := m.SampleOnce(context.Background())
	if err != nil {
		t.Fatalf("second SampleOnce error = %v", err)
	}
	if second.CPUPercent != 50 {
		t.Errorf("second sample CPUPercent = %v, want 50", second.CPUPercent)
	}
	if second.NetRxBytesPerSec <= 0 || second.NetTxBytesPerSec <= 0 {
		t.Errorf("second sample net rates must be positive, got %+v", second)
	}
}

func TestRemoteMonitorSingleFlight(t *testing.T) {
	m := NewRemoteMonitor(nil, time.Second)
	var inFlight, maxInFlight, calls atomic.Int32
	m.probe = func(ctx context.Context) (string, error) {
		n := inFlight.Add(1)
		for {
			old := maxInFlight.Load()
			if n <= old || maxInFlight.CompareAndSwap(old, n) {
				break
			}
		}
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		inFlight.Add(-1)
		return remoteMonitorTestFrame1(), nil
	}

	const goroutines = 6
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			metrics, err := m.SampleOnce(context.Background())
			if err != nil {
				errCh <- err
				return
			}
			if metrics.OSKind != "linux" || metrics.UnavailableReason != "" {
				errCh <- fmt.Errorf("unexpected metrics: %+v", metrics)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("SampleOnce: %v", err)
	}
	if got := maxInFlight.Load(); got != 1 {
		t.Fatalf("max in-flight samples = %d, want 1", got)
	}
	if got := calls.Load(); got != goroutines {
		t.Fatalf("probe calls = %d, want %d", got, goroutines)
	}
}

func TestRemoteMonitorSampleTimeout(t *testing.T) {
	m := NewRemoteMonitor(nil, time.Second)
	m.sampleTimeout = 40 * time.Millisecond
	m.probe = func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}

	start := time.Now()
	_, err := m.SampleOnce(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("SampleOnce error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout took %v, want well under 2s", elapsed)
	}

	// 父 ctx 取消同样应让在途探测快速返回。
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start = time.Now()
	_, err = m.SampleOnce(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SampleOnce error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancellation took %v, want well under 2s", elapsed)
	}
}

func TestRemoteMonitorTimeoutDoesNotSpam(t *testing.T) {
	m := NewRemoteMonitor(nil, 5*time.Millisecond)
	m.sampleTimeout = 15 * time.Millisecond
	var calls, emits atomic.Int32
	m.probe = func(ctx context.Context) (string, error) {
		calls.Add(1)
		<-ctx.Done()
		return "", ctx.Err()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx, func(metrics RemoteMetrics) {
		if metrics.UnavailableReason != "" {
			emits.Add(1)
		}
	})
	if !remoteMonitorTestWaitFor(t, 2*time.Second, func() bool { return emits.Load() >= 1 }) {
		t.Fatal("no unavailable emit after sample timeouts")
	}
	time.Sleep(100 * time.Millisecond)
	if got := emits.Load(); got != 1 {
		t.Fatalf("unavailable emits = %d, want exactly 1 while timeouts persist", got)
	}
	if got := calls.Load(); got < 2 {
		t.Fatalf("probe calls = %d, want retries after timeout", got)
	}
	m.Stop()
}

func TestRemoteMonitorPauseSkipsSampling(t *testing.T) {
	raw := remoteMonitorTestFrame1()
	m := NewRemoteMonitor(nil, 5*time.Millisecond)
	var calls, emitted atomic.Int32
	m.probe = func(ctx context.Context) (string, error) {
		calls.Add(1)
		return raw, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx, func(RemoteMetrics) { emitted.Add(1) })
	if !remoteMonitorTestWaitFor(t, 2*time.Second, func() bool { return calls.Load() > 0 && emitted.Load() > 0 }) {
		t.Fatal("monitor did not produce initial sample")
	}

	m.SetPaused(true)
	// 等待暂停前可能已在途的采样结束。
	time.Sleep(40 * time.Millisecond)
	beforeCalls := calls.Load()
	beforeEmits := emitted.Load()
	time.Sleep(80 * time.Millisecond)
	if afterCalls := calls.Load(); afterCalls != beforeCalls {
		t.Fatalf("paused monitor kept sampling: calls %d -> %d", beforeCalls, afterCalls)
	}
	if afterEmits := emitted.Load(); afterEmits != beforeEmits {
		t.Fatalf("paused monitor kept emitting: emits %d -> %d", beforeEmits, afterEmits)
	}

	m.SetPaused(false)
	if !remoteMonitorTestWaitFor(t, 2*time.Second, func() bool { return calls.Load() > beforeCalls }) {
		t.Fatal("monitor did not resume sampling after unpause")
	}
	m.Stop()
}

func TestRemoteMonitorStopAndCancelNoGoroutineLeak(t *testing.T) {
	t.Run("stop", func(t *testing.T) { remoteMonitorTestNoGoroutineLeak(t, false) })
	t.Run("cancel", func(t *testing.T) { remoteMonitorTestNoGoroutineLeak(t, true) })
}

func remoteMonitorTestNoGoroutineLeak(t *testing.T, cancelContext bool) {
	t.Helper()
	raw := remoteMonitorTestFrame1()
	m := NewRemoteMonitor(nil, 5*time.Millisecond)
	m.probe = func(ctx context.Context) (string, error) { return raw, nil }
	var emitted atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runtime.GC()
	time.Sleep(20 * time.Millisecond)
	baseline := runtime.NumGoroutine()

	m.Start(ctx, func(RemoteMetrics) { emitted.Add(1) })
	if !remoteMonitorTestWaitFor(t, 2*time.Second, func() bool { return emitted.Load() > 0 }) {
		t.Fatal("monitor did not produce any sample")
	}
	if cancelContext {
		cancel()
	} else {
		m.Stop()
	}
	remoteMonitorTestWaitGoroutines(t, baseline)
	if cancelContext {
		m.Stop()
	}
}

func remoteMonitorTestWaitFor(t *testing.T, timeout time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func remoteMonitorTestWaitGoroutines(t *testing.T, limit int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var got int
	for {
		runtime.GC()
		got = runtime.NumGoroutine()
		if got <= limit {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutine leak: baseline %d, now %d", limit, got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
