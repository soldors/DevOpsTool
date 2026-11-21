package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/twgh/xcgui/wapi"
)

const windowTitle = "OpsTool"

func main() {
	render := flag.String("render", "gdi", "gdi（默认工作台）、d2d（兼容性演示）、auto（GDI 工作台）")
	smoke := flag.Bool("smoke", false, "运行界面自检（编辑器高亮 + UI 投递）后退出")
	theme := flag.String("theme", "light", "启动主题：light 或 dark")
	module := flag.String("module", "sql", "启动模块：sql/api/ssh/trace/audit/assets")
	inspector := flag.Bool("inspector", false, "启动即打开详情抽屉")
	size := flag.String("size", "", "逻辑窗口尺寸 WxH，用于回归（例 1024x768）")
	autorun := flag.String("autorun", "", "回归用：启动后自动触发一次运行，值 success/empty/fail/slow/timeout；slow 时 400ms 后停止")
	open := flag.String("open", "", "回归用：启动即展开子视图，如 sftp")
	flag.Parse()
	opts := startOptions{render: *render, smoke: *smoke, theme: *theme, module: *module, inspector: *inspector, size: *size, autorun: *autorun, open: *open}
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !*smoke {
			wapi.MessageBoxW(0, err.Error(), windowTitle, wapi.MB_IconError)
		}
		os.Exit(1)
	}
}

type startOptions struct {
	render    string
	smoke     bool
	theme     string
	module    string
	inspector bool
	size      string
	autorun   string
	open      string
}

func run(opts startOptions) error {
	switch opts.render {
	case "gdi", "auto":
		setProcessDPIAware.Call()
		return runNative(opts)
	case "d2d":
		setProcessDPIAware.Call()
		return runDirect2DDemo(opts.smoke)
	default:
		return fmt.Errorf("未知渲染模式 %q，请使用 auto、d2d 或 gdi", opts.render)
	}
}
