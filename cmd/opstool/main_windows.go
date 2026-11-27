package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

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
	live := flag.Bool("live", false, "使用本机保存的 PostgreSQL 或 SQL Server 连接")
	dataDir := flag.String("data-dir", "", "真实工作区的数据目录")
	paintProbe := flag.Bool("paintprobe", false, "重绘回归：运行脚本化悬停/缩放/最小化序列并打印损伤与 GDI 句柄统计后退出")
	forcedpi := flag.Int("forcedpi", 0, "回归用：强制以指定 DPI（96/120/144/192）渲染，模拟 100%/125%/150%/200% 缩放")
	bigResult := flag.Bool("bigresult", false, "回归用：为当前会话填充 10,000 行宽结果，验证滚动/筛选/排序/分页/导出")
	apiTab := flag.Int("apitab", -1, "回归用：API 页初始子标签（0 参数 1 请求头 2 请求体）")
	apiRespTab := flag.Int("apiresptab", -1, "回归用：API 响应该子标签（0 正文 1 响应头）")
	apiPreset := flag.String("apipreset", "", "回归用：预置 API 响应显示（ok/404/empty/err/timeout）")
	sshState2 := flag.String("sshstate", "", "回归用：预置 SSH 状态（prompt/form/sftp/disconnected）")
	keyboardProbe := flag.Bool("keyboardprobe", false, "无障碍回归：遍历各模块检查焦点链与可读标签后退出")
	apiAuth := flag.String("apiauth", "", "回归用：启动即打开认证弹窗（值可为 apikey/basic/bearer），预置一条已存引用")
	uiaExperimental := flag.Bool("uia-experimental", false, "实验性 UIA 导航与 SQL 控件（默认关闭）")
	uiaProbe := flag.Bool("uia-probe", false, "检查本机 UIAutomationCore 入口并退出")
	flag.Parse()
	if *uiaProbe {
		fmt.Printf("UIAutomationCore provider API available: %t\n", probeUIAutomationCore())
		return
	}
	opts := startOptions{render: *render, smoke: *smoke, theme: *theme, module: *module, inspector: *inspector, size: *size, autorun: *autorun, open: *open, live: *live, dataDir: *dataDir, paintProbe: *paintProbe, forceDPI: int32(*forcedpi), bigResult: *bigResult, apiTab: *apiTab, apiRespTab: *apiRespTab, apiPreset: *apiPreset, sshState: *sshState2, keyboardProbe: *keyboardProbe, apiAuth: *apiAuth, uiaExperimental: *uiaExperimental}
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !*smoke {
			wapi.MessageBoxW(0, err.Error(), windowTitle, wapi.MB_IconError)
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
	autorun         string
	open            string
	live            bool
	dataDir         string
	paintProbe      bool
	forceDPI        int32
	bigResult       bool
	apiTab          int
	apiRespTab      int
	apiPreset       string
	sshState        string
	keyboardProbe   bool
	apiAuth         string
	uiaExperimental bool
}

func run(opts startOptions) error {
	if opts.live {
		if opts.smoke || opts.render == "d2d" || opts.autorun != "" {
			return fmt.Errorf("真实连接模式需使用 GDI，且不支持模拟自检和自动运行")
		}
		if opts.dataDir == "" {
			dir := os.Getenv("LOCALAPPDATA")
			if dir == "" {
				var err error
				dir, err = os.UserConfigDir()
				if err != nil {
					return err
				}
			}
			opts.dataDir = filepath.Join(dir, "OpsTool", "workbench")
		}
	}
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
