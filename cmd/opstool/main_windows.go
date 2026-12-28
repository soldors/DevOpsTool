package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/soldors/winui/host"
)

const (
	windowTitle     = "OpsTool"
	appVersion      = "0.10.0"
	appVersionLabel = windowTitle + " v" + appVersion
)

func main() {
	showVersion := flag.Bool("version", false, "显示 OpsTool 版本后退出")
	render := flag.String("render", "gdi", "gdi 或 auto（工作台）、d2d（仅用于自检）")
	smoke := flag.Bool("smoke", false, "运行界面自检（编辑器高亮 + UI 投递）后退出")
	theme := flag.String("theme", "", "启动主题：light 或 dark（省略时使用 settings.json）")
	module := flag.String("module", "", "启动模块：home/sql/api/ssh/trace/audit/assets")
	inspector := flag.Bool("inspector", false, "启动即打开详情抽屉")
	size := flag.String("size", "", "逻辑窗口尺寸 WxH，用于回归（例 1024x768）")
	open := flag.String("open", "", "启动即打开指定视图（conn 为新建连接，settings 为设置）")
	live := flag.Bool("live", true, "兼容旧启动命令，工作台默认使用真实配置")
	dataDir := flag.String("data-dir", "", "真实工作区的数据目录")
	paintProbe := flag.Bool("paintprobe", false, "重绘回归：运行脚本化悬停/缩放/最小化序列并打印损伤与 GDI 句柄统计后退出")
	forcedpi := flag.Int("forcedpi", 0, "回归用：强制以指定 DPI（96/120/144/192）渲染，模拟 100%/125%/150%/200% 缩放")
	apiTab := flag.Int("apitab", -1, "回归用：API 页初始子标签（0 参数 1 请求头 2 请求体）")
	apiRespTab := flag.Int("apiresptab", -1, "回归用：API 响应该子标签（0 正文 1 响应头）")
	keyboardProbe := flag.Bool("keyboardprobe", false, "无障碍回归：遍历各模块检查焦点链与可读标签后退出")
	uiaExperimental := flag.Bool("uia-experimental", false, "实验性 UIA 导航与 SQL 控件（默认关闭）")
	uiaProbe := flag.Bool("uia-probe", false, "检查本机 UIAutomationCore 入口并退出")
	workspaceCheck := flag.Bool("workspace-check", false, "验证默认工作区访问及隔离启动，不打开窗口")
	flag.Parse()
	if *workspaceCheck {
		dir, err := defaultWorkspaceDir()
		if err == nil {
			err = checkWorkspaceStartup(dir)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("PASS workspace access and isolated live startup")
		return
	}
	if *showVersion {
		fmt.Println(appVersionLabel)
		return
	}
	if *uiaProbe {
		fmt.Printf("UIAutomationCore provider API available: %t\n", probeUIAutomationCore())
		return
	}
	opts := startOptions{render: *render, smoke: *smoke, theme: *theme, module: *module, inspector: *inspector, size: *size, open: *open, dataDir: *dataDir, paintProbe: *paintProbe, forceDPI: int32(*forcedpi), apiTab: *apiTab, apiRespTab: *apiRespTab, keyboardProbe: *keyboardProbe, uiaExperimental: *uiaExperimental}
	if opts.verificationMode() {
		os.Exit(host.RunChecks(5*time.Minute, func() int {
			useCheckClipboard()
			if err := run(opts); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}))
	}
	if !*live {
		fmt.Fprintln(os.Stderr, "工作台已切换为真实配置，请移除 -live=false")
		os.Exit(2)
	}
	if err := run(opts); err != nil {
		var inUse *workspaceInUseError
		if errors.As(err, &inUse) {
			if wakeExistingWorkspaceInstance(inUse.dir) {
				return
			}
			fmt.Fprintln(os.Stderr, err)
			showWorkspaceInUse(inUse, opts)
		} else {
			fmt.Fprintln(os.Stderr, err)
			showStartupNotice(windowTitle, err.Error(), opts)
		}
		os.Exit(1)
	}
}

type startOptions struct {
	render          string
	smoke           bool
	theme           string
	module          string
	inspector       bool
	size            string
	open            string
	dataDir         string
	paintProbe      bool
	forceDPI        int32
	apiTab          int
	apiRespTab      int
	keyboardProbe   bool
	uiaExperimental bool
}

func (opts startOptions) verificationMode() bool {
	return opts.smoke || opts.paintProbe || opts.keyboardProbe
}

func run(opts startOptions) error {
	if err := checkWindowsStartupGate(); err != nil {
		return err
	}
	if opts.verificationMode() {
		cleanup, err := useTemporaryUserProfile()
		if err != nil {
			return err
		}
		defer cleanup()
	}
	if !opts.verificationMode() && opts.dataDir == "" {
		dir, err := defaultWorkspaceDir()
		if err != nil {
			return err
		}
		opts.dataDir = dir
	}
	switch opts.render {
	case "gdi", "auto":
		enableProcessDPIAwareness()
		return runNative(opts)
	case "d2d":
		if !opts.smoke {
			return fmt.Errorf("D2D 仅用于 -smoke 自检，工作台请使用 GDI")
		}
		enableProcessDPIAwareness()
		return runDirect2DDemo(opts.smoke)
	default:
		return fmt.Errorf("未知渲染模式 %q，请使用 auto、d2d 或 gdi", opts.render)
	}
}

func defaultWorkspaceDir() (string, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		var err error
		dir, err = os.UserConfigDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "OpsTool", "workbench"), nil
}
