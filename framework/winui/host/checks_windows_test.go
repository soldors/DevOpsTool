package host

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const helperMode = "WINUI_TEST_JOB_MODE"

func TestMain(m *testing.M) {
	timeout := time.Duration(0)
	if os.Getenv(helperMode) == "timeout" {
		timeout = 1200 * time.Millisecond
	}
	os.Exit(RunChecks(timeout, func() int {
		switch os.Getenv(helperMode) {
		case "exit", "timeout", "abort":
			cmd := exec.Command(os.Args[0], "-test.run=^$")
			cmd.Env = append(os.Environ(), helperMode+"=leaf")
			if err := cmd.Start(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
			fmt.Printf("leaf=%d\n", cmd.Process.Pid)
			if os.Getenv(helperMode) != "exit" {
				time.Sleep(12 * time.Second)
			}
			return 23
		case "leaf":
			time.Sleep(12 * time.Second)
			return 0
		}
		return m.Run()
	}))
}

func TestPrivateDesktop(t *testing.T) {
	if err := CheckDesktop(false); err != nil {
		t.Fatal(err)
	}
	if err := verifyDesktop(desktopPrefix+strings.Repeat("0", 32), false); err == nil {
		t.Fatal("accepted wrong desktop")
	}
	t.Log("isolated desktop", os.Getenv(marker))
	if os.Getenv("WINUI_CHECK_LEAF") != "" {
		return
	}
	c := exec.Command(os.Args[0], "-test.run=^TestPrivateDesktop$", "-test.v")
	c.Env = append(os.Environ(), "WINUI_CHECK_LEAF=1")
	out, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(out), os.Getenv(marker)) {
		t.Fatalf("descendant %v %s", err, out)
	}
	c = exec.Command(os.Args[0], "-test.run=^TestPrivateDesktop$", "-test.v")
	c.Env = append(os.Environ(), marker+"="+desktopPrefix+strings.Repeat("0", 32))
	if out, err = c.CombinedOutput(); err == nil || !strings.Contains(string(out), "unexpected test desktop") || strings.Contains(string(out), "=== RUN") {
		t.Fatalf("forged marker %v %s", err, out)
	}
}

func TestCheckProcessTree(t *testing.T) {
	// This test starts a second controller inside the test job.
	if v := windows.RtlGetVersion(); v.MajorVersion == 6 && v.MinorVersion < 2 {
		t.Skip("nested jobs need Windows 8+")
	}
	for _, mode := range []string{"exit", "timeout", "abort"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^$")
			for _, kv := range os.Environ() {
				if !strings.HasPrefix(kv, marker+"=") {
					cmd.Env = append(cmd.Env, kv)
				}
			}
			cmd.Env = append(cmd.Env, helperMode+"="+mode)
			var out []byte
			var err error
			if mode == "abort" {
				// Kill just the controller. Its job handle must not have been
				// inherited by either the worker or its sleeping child.
				stdout, e := cmd.StdoutPipe()
				if e != nil {
					t.Fatal(e)
				}
				if e = cmd.Start(); e != nil {
					t.Fatal(e)
				}
				out, e = bufio.NewReader(stdout).ReadBytes('\n')
				killErr := cmd.Process.Kill()
				err = cmd.Wait()
				if e != nil || killErr != nil {
					t.Fatalf("abort: read=%v kill=%v", e, killErr)
				}
			} else {
				out, err = cmd.CombinedOutput()
			}
			if err == nil || cmd.ProcessState == nil {
				t.Fatalf("expected test child failure: %v %s", err, out)
			}
			var pid uint32
			if _, parseErr := fmt.Sscanf(string(out), "leaf=%d", &pid); parseErr != nil || pid == 0 {
				t.Fatalf("missing leaf: %s", out)
			}
			if mode == "exit" && cmd.ProcessState.ExitCode() != 23 {
				t.Fatalf("exit code lost: %v %s", err, out)
			}
			if mode == "timeout" && (cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), "timed out")) {
				t.Fatalf("timeout not propagated: %v %s", err, out)
			}
			h, e := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
			if e == windows.ERROR_INVALID_PARAMETER { // process object already released
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			defer windows.CloseHandle(h)
			if s, e := windows.WaitForSingleObject(h, 2000); e != nil || s != windows.WAIT_OBJECT_0 {
				t.Fatalf("leaf %d still running: %d %v", pid, s, e)
			}
		})
	}
}
