//go:build windows

package ocihook

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"opstool/internal/adapters/tracer"
)

func startMockClient(t *testing.T, arch string, args ...string) uint32 {
	t.Helper()
	if arch == "amd64" && runtime.GOARCH != "amd64" {
		t.Skip("amd64 mock target requires amd64 test binary")
	}
	dir := t.TempDir()
	for _, name := range []string{"oci.dll", "mock_client.exe"} {
		data, err := os.ReadFile(filepath.Join("testdata", arch, name))
		if err != nil {
			t.Fatalf("testdata/%s/%s missing: %v", arch, name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if len(args) == 0 {
		args = []string{"--seconds", "20", "--workers", "3"}
	}
	cmd := exec.Command(filepath.Join(dir, "mock_client.exe"), args...)
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := uint32(cmd.Process.Pid)
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if ok, _ := hasOCIModule(pid); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("mock client did not load oci.dll")
		}
		time.Sleep(30 * time.Millisecond)
	}
	return pid
}

func countHookModules(t *testing.T, pid uint32, arch targetArch) int {
	t.Helper()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE|windows.TH32CS_SNAPMODULE32, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snap)
	n := 0
	want := hookBaseName(arch)
	var m windows.ModuleEntry32
	m.Size = uint32(unsafe.Sizeof(m))
	for err = windows.Module32First(snap, &m); err == nil; err = windows.Module32Next(snap, &m) {
		if strings.EqualFold(windows.UTF16ToString(m.Module[:]), want) {
			n++
		}
	}
	return n
}

func pollUntil(t *testing.T, e *Engine, timeout time.Duration, done func([]tracer.TraceEvent) bool) []tracer.TraceEvent {
	t.Helper()
	var all []tracer.TraceEvent
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		evs, err := e.Poll(ctx)
		cancel()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		all = append(all, evs...)
		if done != nil && done(all) {
			return all
		}
		if e.Finished() {
			return all
		}
	}
	if done != nil {
		t.Fatalf("timed out waiting for events; got %d: %s", len(all), summarizeEvents(all))
	}
	return all
}

func summarizeEvents(evs []tracer.TraceEvent) string {
	var b strings.Builder
	for i, ev := range evs {
		if i >= 8 {
			break
		}
		b.WriteString("[" + string(ev.Kind) + " " + strings.TrimSpace(ev.SQL) + " rows=" + itoa64(ev.RowCount) + " params=")
		for _, p := range ev.Params {
			b.WriteString(p.Name + "=" + p.Value + ";")
		}
		b.WriteString("] ")
	}
	return b.String()
}

func TestEngineMockInjectionCaptureStopReattach(t *testing.T) {
	for _, arch := range []string{"amd64", "386"} {
		t.Run(arch, func(t *testing.T) {
			pid := startMockClient(t, arch)
			cfg := Config{PID: pid, AppName: "mock_client.exe", Host: "testhost"}
			e := NewEngine(cfg)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			if err := e.Start(ctx); err != nil {
				t.Fatalf("Start: %v", err)
			}
			reported := false
			evs := pollUntil(t, e, 8*time.Second, func(evs []tracer.TraceEvent) bool {
				var gotSelect, gotUpdate, gotErr, gotTx, gotWild, gotDecode bool
				var errLogged, wildLogged bool
				for _, ev := range evs {
					sql := strings.TrimSpace(ev.SQL)
					switch {
					case strings.HasPrefix(sql, "SELECT empno"):
						if ev.RowCount == 12 && len(ev.Params) >= 3 {
							gotSelect = true
						}
					case strings.HasPrefix(sql, "UPDATE emp"):
						if ev.RowCount == 7 && len(ev.Params) == 2 && ev.Params[0].Value == "123" {
							gotUpdate = true
						}
					case strings.HasPrefix(sql, "SELECT FAIL_NOW"):
						if !errLogged {
							errLogged = true
							t.Logf("ERR EVENT %+v raw=%+v", ev, ev.Raw)
						}
						if ev.Error && ev.Raw["message"] != "" && strings.Contains(ev.Raw["message"], "ORA-00942") {
							gotErr = true
						}
					case strings.HasPrefix(sql, "SELECT :wild"):
						if !wildLogged {
							wildLogged = true
							t.Logf("WILD EVENT %+v", ev)
						}
						if len(ev.Params) == 1 && strings.Contains(ev.Params[0].Value, "无法读取") {
							gotWild = true
						}
					case ev.Kind == "COMMIT" || ev.Kind == "ROLLBACK":
						gotTx = true
					case strings.HasPrefix(sql, "DECODE_PROBE"):
						want := map[string]string{
							":dec": "123.45", ":neg": "-123", ":date": "2024-01-02 03:04:05",
							":bf": "1.5", ":dbl": "2.25", ":uin": "4000000000",
							":lob": "<LOB>", ":cur": "<CURSOR>", ":unk": "<dty=999, len=8>", ":utf": "中文",
						}
						gotDecode = len(ev.Params) == len(want)
						for _, p := range ev.Params {
							if want[p.Name] != p.Value {
								gotDecode = false
							}
						}
					}
				}
				if !reported && gotSelect && gotUpdate && gotErr && gotWild && gotDecode {
					reported = true
					t.Logf("predicate flags: select=%v update=%v err=%v wild=%v tx=%v count=%d", gotSelect, gotUpdate, gotErr, gotWild, gotTx, len(evs))
				}
				return gotSelect && gotUpdate && gotErr && gotTx && gotWild && gotDecode
			})
			var selectSeen, nullSeen, loginSeen, txSeen bool
			for _, ev := range evs {
				if ev.ClientPID != int(pid) {
					t.Fatalf("ClientPID=%d want %d", ev.ClientPID, pid)
				}
				if ev.Engine != "oracle" || ev.AppName != "mock_client.exe" || ev.ClientHost != "testhost" || ev.OracleSample != "本机 OCI" {
					t.Fatalf("event identity fields wrong: %+v", ev)
				}
				if ev.Login == "scott" && ev.Database == "ORCLPDB1" {
					loginSeen = true
				}
				if strings.HasPrefix(strings.TrimSpace(ev.SQL), "SELECT empno") {
					selectSeen = true
					for _, p := range ev.Params {
						if p.Name == ":maybe" && p.Value == "<NULL>" {
							nullSeen = true
						}
					}
					if ev.RowCount != 12 {
						t.Fatalf("SELECT fetch rowcount not backfilled: %+v", ev)
					}
				}
				if ev.Kind == "COMMIT" || ev.Kind == "ROLLBACK" {
					txSeen = true
				}
			}
			if !selectSeen || !nullSeen || !loginSeen || !txSeen {
				t.Fatalf("missing semantic coverage: select=%v null=%v login=%v tx=%v events=%s",
					selectSeen, nullSeen, loginSeen, txSeen, summarizeEvents(evs))
			}
			// Stop must not kill the target or unload the hook module.
			if err := e.Stop(context.Background()); err != nil {
				t.Fatal(err)
			}
			if ok, _ := hasOCIModule(pid); !ok {
				t.Fatal("target process exited after Stop")
			}
			ta := archAMD64
			if arch == "386" {
				ta = arch386
			}
			if n := countHookModules(t, pid, ta); n != 1 {
				t.Fatalf("hook module count after Stop=%d want 1 (no unload)", n)
			}
			// A stopped DLL must be quiet; then a fresh engine on the same PID
			// must reattach by only providing a new pipe/boot mapping.
			time.Sleep(250 * time.Millisecond)
			e2 := NewEngine(cfg)
			ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel2()
			if err := e2.Start(ctx2); err != nil {
				t.Fatalf("reattach Start: %v", err)
			}
			evs2 := pollUntil(t, e2, 6*time.Second, func(evs []tracer.TraceEvent) bool { return len(evs) > 0 })
			if len(evs2) == 0 {
				t.Fatal("no events captured after reattach")
			}
			if n := countHookModules(t, pid, ta); n != 1 {
				t.Fatalf("hook module duplicated after reattach: %d", n)
			}
			if err := e2.Stop(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEngineTargetExitIsGraceful(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("uses amd64 mock client")
	}
	// Give the mock enough lifetime to survive a slow/loaded injection start;
	// the test then waits for its natural exit to verify graceful shutdown.
	pid := startMockClient(t, "amd64", "--seconds", "4", "--workers", "1")
	e := NewEngine(Config{PID: pid, AppName: "mock_client.exe", Host: "testhost", PollHold: 50 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !e.Finished() && time.Now().Before(deadline) {
		pctx, pcancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, err := e.Poll(pctx)
		pcancel()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Poll error: %v", err)
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !e.Finished() {
		t.Fatal("target exit was not detected")
	}
	if n := e.Notice(); !strings.Contains(n, "目标进程已退出") {
		t.Fatalf("target exit notice=%q", n)
	}
	_ = e.Stop(context.Background())
}
