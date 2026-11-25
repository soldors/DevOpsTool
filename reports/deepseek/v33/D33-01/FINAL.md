# D33-01 · SQL 工作台恢复与缩放交互 · FINAL

轮次 D3601–D3650 · start `v33-D33-01-start` = `v33-deepseek-baseline`。

## 状态（50/50：41 PASS / 9 PARTIAL / 0 BLOCKED）
- 会话恢复 D3601–D3605：全 PASS（按稳定会话身份恢复活动标签、查找、重排、反向选区、首可见行）。
- 焦点回访 D3606–D3610：全 PASS（切模块往返、状态提示、详情关闭、查找关闭、模态 Esc 退出）。
- 紧凑交互 D3611–D3615：全 PASS（760/1000 主按钮可达、详情展开、长标签溢出、分栏捕获丢失）。
- 标题栏 D3616–D3620：D3616–D3618 PASS（品牌命中、控件互斥、最大化还原语义）；**D3619/D3620 PARTIAL**（实体双击/拖动）。
- 字体与标注 D3621–D3625：全 PASS（UI 缺失回退、等宽回退、品牌字体、混排基线、144/192 名称省略）。
- 图标呈现 D3626–D3630：全 PASS（六模块缓存、最大化还原形状、主题颜色、192DPI 边界、六轮往返资源）。
- 模态与子窗 D3631–D3635：D3631/D3633/D3634/D3635 PASS；**D3632 PARTIAL**（原生另存为归属）。
- 可恢复失败 D3636–D3640：全 PASS（重试入口、读取中提示、只读状态、取消后可用、失败会话隔离）。
- 目标系统 D3641–D3645：**全 PARTIAL**（TARGET：Win7 x86/x64、Win10、异 DPI、RDP）。
- 包交接 D3646–D3650：全 PASS（窗口矩形、焦点事件表、截图索引、负例与待验口径、包报告）。

## 实际产品改动（DeepSeek 所有权内）
1. 新增 `cmd/opstool/ui_v33_shell_focus_windows.go`：按 **(hwnd, module, session)** 记忆并回访键盘焦点；
   解析优先级 = 显式目标 → 同动作种类 → 会话记忆 → 首个可聚焦项（仅当有目标时兜底）。
2. `cmd/opstool/chrome_windows.go paintFrame`：接入上述解析，检测会话/模块切换与重排，
   替代原先“清空 focusAfterPaint 后焦点落回首个命中项”的行为。
   - 修前复现：`TestV33SessionStableFocusRestore` 内清空记忆段，焦点落到搜索框（首个命中项）；
   - 修后：切标签/切模块往返回到该会话原操作位置。

## 证据
- `checks/`：各组 `go test -json -count=1` 日志、D3619/D3620/D3632/D3641–D3645 的 LOCAL/TARGET 缺项文档、
  D3646 窗口矩形与候选哈希、D3647 焦点事件表、D3648 截图索引、D3649 负例与口径。
- `shots/D3648-sql-1280x800-light.png`。
- `PROGRESS.csv` 50 行。

## 门禁
- 本包定向用例全部 run/pass；`go vet ./cmd/opstool` = 0；`go build ./...`（x64）= 0。
- 候选 `dist/v33-win-x64.exe`（SHA256 93EB37CE…DAD70）本机启动到首帧，窗口 `[287,176,1420,843]`。

## 实机缺项（9 项 PARTIAL）
实体双击/拖动（D3619/D3620）、原生另存为归属（D3632）、Win7 SP1 x86/x64（D3641/D3642）、Win10（D3643）、异 DPI（D3644）、RDP（D3645）。

## 交接
- 下一包 D33-02（D3651–D3700，SQL 目录、编辑与执行入口闭环）start = 本包 end。
