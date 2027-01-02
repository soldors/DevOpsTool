// Command loganalyzer is a standalone, local, read-only WinUI log analyzer.
// It uses only the public WinUI packages and never opens a file unless the
// user selects it. Supports -smoke on a private isolated desktop.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/soldors/winui/host"
)

func runInteractive() error {
	a := newApp(defaultSettingsPath())
	err := host.Run(func(h *host.App) error {
		_, err := openMainWindow(h, a)
		return err
	})
	// The message pump has exited. Do not terminate the process while an
	// export is still closing its file and removing its temporary name.
	a.shutdown()
	a.workers.Wait()
	return err
}

func main() {
	smoke := flag.Bool("smoke", false, "在隔离私有桌面运行合成日志自检并退出")
	flag.Parse()
	if *smoke {
		os.Exit(host.RunChecks(90*time.Second, func() int {
			if err := runSmoke(); err != nil {
				fmt.Fprintln(os.Stderr, "P37 smoke failed:", err)
				return 1
			}
			fmt.Println("P37_SMOKE_PASS")
			return 0
		}))
	}
	if err := runInteractive(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
