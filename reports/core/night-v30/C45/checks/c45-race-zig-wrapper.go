package main

import (
	"os"
	"os/exec"
	"strings"
)

func main() {
	zig := `C:\Users\admin\AppData\Local\Microsoft\WinGet\Links\zig.exe`
	args := append([]string{"cc"}, os.Args[1:]...)
	linking := false
	for _, arg := range args {
		if arg == "-c" || strings.HasPrefix(arg, "-c") || arg == "-E" || arg == "-M" || arg == "-MM" {
			linking = false
			break
		}
		if strings.HasSuffix(strings.ToLower(arg), ".o") || strings.HasSuffix(strings.ToLower(arg), ".obj") {
			linking = true
		}
	}
	if linking {
		args = append(args, `C:\Program Files (x86)\Windows Kits\10\Lib\10.0.26100.0\um\x64\synchronization.lib`)
	}
	cmd := exec.Command(zig, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		os.Exit(1)
	}
}
