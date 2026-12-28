# WinUI 仓内抽取计划与测量记录

以主干 a98bd80f 为起点。每批只迁移一到两个独立职责，用原调用接口适配。每个切片在独立工作树上通过门禁和业务测试后合回本地 main，不挂长期集成分支。失败时可以单独回退切片，不改用户工作区和数据格式。

## v0.1 范围

最多五个库包，按需求创建。上层依赖下层，uitest 仅供测试。examples 下的可执行示例通过公开接口使用框架。

| 包 | 所有权 |
| --- | --- |
| framework/winui/internal/win32 | ABI、GDI 句柄所有权、原生文件对话框 |
| framework/winui/gfx | 几何、颜色、离屏表面、SDF、主题、后续字体测量及图标 |
| framework/winui/host | UI 线程、窗口消息、DPI、任务代次、命中、焦点、IME、子窗与浮层 |
| framework/winui/widget | 按钮、输入框、菜单、滚动条、标签、图表 |
| framework/winui/uitest | 递归源码检查、字体约束、DPI、主题与句柄测试 |

App 持有消息泵。每个窗口持有独立 DPI、主题值、绘图资源和子窗，按所有权逆序销毁。禁止在框架中使用全局活动窗口、全局 DPI 或跨窗口可变位图缓存。每个窗口的任务代次在销毁时失效。窗口布局完成后再重算子窗矩形与裁剪。

后续交互沿用可比较的 WidgetID 和 CommandID。ID 由窗口根、组件路径、稳定行主键及控件局部键共同确定，PushID/PopID 配对，调试时检查帧内重复键。排序不改行标识，数据版本另作过期校验。禁止按显示序号绑定选中行或在每帧为每行创建捕获业务对象的闭包。先在独立资源监控示例验证绘图和双窗。P4–P5 用进程筛选 EDIT、设置弹窗、IME 与滚动裁剪通过回归后，再逐步替换 OpsTool 业务弹窗。

## 依赖切断清单

默认 windows/amd64，CGO_ENABLED=0。按 go list 选入的 345 个生产文件统计。用 go/types.Info.Uses 将标识符引用映射到声明文件，排除组内和标准库引用后，第一组 13 文件 2526 行，依赖 13 个组外文件、被 178 个组外文件引用。第二组 8 文件 2892 行，分别为 66、130。下表按职责迁移，保留右侧业务处理。

| 来源 | 下沉能力 | 保留或先切断的依赖 |
| --- | --- | --- |
| paint_buffer、icon_antialias | DIB 与兼容位图创建、选择、释放 | 整帧脏区、弹窗回收、图标重试 |
| sdf_aa、sdf_path | 形状覆盖率、预乘与合成、几何 | 设置阴影调色板、原生兜底、侧栏裁剪 |
| draw、font | GDI 文本、字体栈、分段度量 | SQL 浏览器多边形、字体偏好 |
| theme、ui_tokens | 语义颜色、字体角色 | moduleOrder、导航宽度、用户强调色配置 |
| icons | 缩放、覆盖率 | 模块图形及全局 gDPI |
| hit、hover | 命中次序、焦点链、脏区 | resultSnapshot、catalogRowScope、业务命令 |
| compat_osversion、memory_bounded | OS 特性探测 | 进程私有内存采样与底栏缓存保留在应用 |
| chrome、dpi_owner | 非客户区、窗口几何、布局注册 | 连接输入、模块绘制、业务弹窗布局 |
| flat_edit、modal_layout_ssot | 编辑框托管、批量定位和裁剪 | 密码策略、字段校验与弹窗语义 |
| tooltip_popup、slim_scroll_core | 非激活浮层、滚动几何 | 文件路径、结果集与会话拖动上下文 |
| ime、clipboard_async | 组合态、异步抓取与重试 | 焦点代次及 SQL、SSH、API 各自应用输入的条件 |

## P0 基线

Windows build 26300，Go 1.26.1 amd64，i7-12700H。基于 a98bd80f 仅添加固定输入的基准。首页使用 144 DPI、31 个样本、336×120 逻辑像素，包含清底与 GdiFlush。滚动使用 10 万行、40 行视口和 900 像素轨道，不包含绘制。三轮中位数仅用于同机对照。

| 场景 | 三次 ns/op | 中位 B/op | allocs/op |
| --- | --- | --- | --- |
| 首页单图重绘 | 1012797 / 893825 / 867176 | 6202 | 64 |
| 滚动条拖动 | 29.28 / 30.61 / 27.56 | 0 | 0 |

重绘 GDI 增量 0/0/0，USER 增量 2/2/0。独立双 HWND 测试预热后 GDI 2→2，USER 3→3。应用门禁 GDI 117→117，离屏 GDI 88→88、USER 38→38。应用与框架测试均保留。双窗测试用真实 HWND 注入逻辑 DPI，实机跨屏和 Win7 上机需另验。

## P1 接入与回归

框架内部新增 win32 与 gfx。兼容位图和 32 位 DIB 由 Surface 管理，借用的 Pixels 在 Close 后失效。每个 Raster 独立持有临时表面和有界掩码缓存，负责线段、圆、渐变面积及覆盖率合成。首页绘图器持有自己的 Raster，主题基础色按值传递。应用旧版仅接收 DC 的绘图入口仍共用加锁的兼容适配器，圆角分块、阴影策略和系统回退暂留应用层，不在框架里引入当前窗口或 DPI 单例。

在同一台机器上用 P0、P1 测试程序交替跑各 6 轮，每轮 500 ms。下列为中位数。重绘的 GDI 增量每轮均为 0。双窗口测试关闭第二窗口后逐像素比对第一窗口，再重绘复核，预热后 5 轮 GDI 6→6、USER 3→3。

| 项目 | P0 | P1 | 两版分配情况 |
| --- | ---: | ---: | --- |
| 单图重绘 | 922206.5 ns/op | 921143.5 ns/op | 6200.5 B/op，64 allocs/op |
| 滚动条拖动 | 29.63 ns/op | 30.105 ns/op | 0 B/op，0 allocs/op |

用固定的 95.5% 系统盘占用数据检查首页，96、144、192 DPI × 浅深 × 悬停前后共 12 幅图和 a98bd80f 的基线输出逐字节相同。P1 的独立场景为测试夹具。独立资源监控程序的窗口壳、真实采样及交互留到窗口宿主阶段。

## P1.5 独立模块

[framework/winui](../framework/winui/README.md) 自带 go.mod、go.sum、源码、规范和独立验证入口。应用用 `github.com/soldors/winui v0.0.0` 配合相对路径 `replace` 直接使用同一份代码。只需复制该目录即可给其他项目接入。模块尚未发布。当前没有 go.work 依赖。以后拆仓并发版时，更换版本并移除替换项即可。

根目录的 `go test ./...` 和 `go vet ./...` 不递归进入独立模块。根脚本 `scripts/test-winui.ps1` 转发到模块内的脚本，正式构建和推送前检查分别覆盖两种架构。导出应用源码时同时保留 `framework/winui`，以便本地替换路径可用。

独立门禁用临时项目编译 hello 示例，读取生成的 PNG 验证像素。示例不依赖窗口宿主。P2 处理字体、测量、图标与主题整合，P3 开始验证多窗口宿主和资源监控程序。

## P2 字体、测量、图标和主题

- 框架按 DPI、渲染质量创建窗口私有的 FontSet，相同字体族、字号、字重共用 HFONT。应用通过适配层保留旧的句柄配对、设置持久化和诊断输出。FontSet 释放时一次性回收句柄。
- 公开 Font 可独立测量、分段单行绘制、折行与省略。混合文字的光标和绘制按相同分段计算。实际系统字体与用户偏好仍影响不同机器上的像素结果。
- IconCache 按窗口持有四倍采样图标。应用的标题栏与加号复用通用线形图标。模块专用图形、原生回退与低内存恢复策略继续由应用提供。模块编号范围按模块数量预留，避免首页和上级目录共用缓存键。
- 共享浅深主题、工具面板色阶和强调色派生规则由 gfx.Theme 提供。colorToken、wsPalette 和 v4Palette 保持为旧绘制接口的映射，保留深色工作区和一般面板之间的对比度差异。
- 以 7257dcb4 为基线，使用测试覆盖层比对 96/120/144/168/192 DPI、浅深主题、三种强调色和三档文字渲染共 90 组。检查字体实际名称、文字宽高、折行高度、主题字段、文本与搜索和设置图标的位图。常驻回归由应用 UI 门禁、框架资源测试及外部项目示例提供。

## 验收

```powershell
$env:CGO_ENABLED = '0'
go test -run '^$' -bench '^BenchmarkWinUI' -benchmem -benchtime=500ms -count=3 ./cmd/opstool
.\scripts\test-winui.ps1
.\scripts\test-winui.ps1 -Win7 -GoExe 'C:\SDK\go-win7\bin\go.exe'
go vet ./...
go test -count=1 ./internal/... ./cmd/opstool
.\scripts\build.ps1 -Arch all -Release
.\scripts\build.ps1 -Win7 -GoExe 'C:\SDK\go-win7\bin\go.exe' -Arch all -Release
```

将示例 SDK 路径替换为已安装的 XTLS/go-win7。独立脚本验证两种架构的依赖闭包及框架，正式构建额外运行双架构应用 UI 门禁、386 的真实原子字段对齐测试和系统版本门禁。项目使用 .githooks/pre-push 时也会运行双架构框架测试。
