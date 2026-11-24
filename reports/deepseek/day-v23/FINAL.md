# day-v23 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `day-v23-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\day-v23\deepseek-ui`。
- 源码起 SHA：`day-v23-follow-up-base` = `b3a4647`（产品基线 `3461596`）。
- 源码止 SHA（HEAD）：`8e20d39`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1；VS2022 MSVC（原生接收器）；嵌入式 Scintilla/Lexilla；嵌入式 PG16 回环。**缺：独占授权前台、独立 Win7 SP1/Win10 目标机、异 DPI 显示器、RDP、Narrator**（桌面与 GLM 共用）。实验 UIA 默认关。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | SQL 资源栏文字与徽标分区 | **PASS** | `8c3ff96` | 修前 6 配置重叠→修后 0；动态 badgeW+省略；96/120/144 浅深紧凑截图 |
| D2 | Scintilla 选区和视口恢复 | **PASS** | `044dddf` | 存 selStart/selEnd+scrollTop，切/重建恢复+夹紧；真实子窗 CJK+补充平面 |
| D3 | SQL 资源树键盘可达与目标隔离 | **PASS** | `3273a7b` | Enter 分发 browse/object；browse 不改 assetID/RunID；Tab 可达 |
| D4 | UIA 双进程归属与结构参数验收 | **PASS** | `f00731b` | PID 绑定接收器；A-only prop=2/struct=4 x64/x86，B 隔离；空 RuntimeID 记录 |
| D5 | SQL 另存为原生回焦验收 | PARTIAL | `f82ec3d` | 3461596 回焦(取消/确认/视图失效守卫) INJECT+loopback；原生前台缺 |
| D6 | 微软拼音组合和查找交互 | PARTIAL | `ee8dce9` | IME/find 注入 9 PASS；真实拼音前台缺 |
| D7 | 标题栏图标与紧凑布局 | **PASS** | `4fd7de3` | 5 宽度图标在栏内/不重叠/正尺寸 + normal/compact 截图；真实拖动渐前台 |
| D8 | Win7 SP1 和 Win10 独立验收 | PARTIAL | `ab12da6` | Win7 x86/x64 + Win10 x64 候选 SHA + LOCAL 冒烟；目标机缺 |
| D9 | 跨 DPI、RDP 与读屏 | PARTIAL | `b59f67c` | 双屏同 DPI(96)放置 + 几何；异 DPI/RDP/Narrator 缺 |
| D10 | 真实 GDI 绘制循环与资源 | **PASS** | `8e20d39` | paintprobe 有效内部 DC：blank-cursor delta=0、resize、GDI 104→103 |

**6 PASS / 4 PARTIAL / 0 BLOCKED。**

## 产品修复（本线所有权内，真实缺陷）

- **D1** `paint_sql_windows.go paintSidebar`：长名/驱动库名与「已绑定/只读」徽标**布局竞争**（旧 reserve 固定 px(30) 落入徽标区）→ 改**按行动态 badgeW 预留 + 徽标右对齐 + 按可用宽度省略**，完整名留 hit 标签。修前 6 配置重叠，修后 0（几何断言）。
- **D2** 选区/视口恢复：`session` 加 `selStart/selEnd`；`interaction_windows.go saveSessionView` 存完整选区+首可见行、新增 `restoreSessionView`；`native_windows.go activateSession/ensurePane` 恢复并**按文本长度夹紧**。真实子窗 CJK+补充平面选区[22,34]+首可见行恢复。
- **D3** `interaction_windows.go onKeyDown` vkReturn 分发加 `"browse","object"`：资源树 Enter 可激活连接(浏览，不改执行目标/RunID)/对象(详情)。

> 共享文件改动均限规定范围：`app_windows.go` 仅 session 编辑器视图字段（selStart/selEnd）；`interaction_windows.go` 仅 D2 视图保存/恢复与 D3 资源树 Enter 分发键。Core 的 result/export/sqltext 未改。

## 待实机 / 环境缺项（PARTIAL 原因）

- **D5** 独占前台原生另存为（取消/确认/Enter 重开/Esc/关窗/后台完成保留用户焦点）。
- **D6** 独占前台真实微软拼音组合/候选窗/查找。
- **D8** 独立 Win7 SP1 x86/x64 / Win10 目标机（候选 SHA 已给）。
- **D9** 异 DPI 显示器 + RDP + Narrator。
- **D7** 真实前台拖动/双击标题最大化（几何/截图已 PASS）。

## Codex 联调项

- 无新增共享路由/构建需 Codex 改代码；D2/D3 改动在允许的共享文件内且限规定函数（已列）。
- D4 空 RuntimeID 回调：平台标准 provider 结构回调不回填 pRuntimeId（请求参数有、客户端回调空），非本线可改；客户端可经 `sender->GetRuntimeId()` 自取。

## 门禁

- x64/x86 `go build ./...`=0；`go vet ./...`=0；`go test -count=1 ./cmd/opstool/`=ok(23.4s)；定向回归（D1–D10）全 PASS。

## 参考（DevTools R01/R05/R07）

- R01 对象树：D1 资源栏分区、D3 键盘浏览/执行分离；R05 编辑器状态：D2 选区/视口保存恢复；R07 原生无障碍：D4 PID 绑定原生 MTA 接收器。实际采用点见各 RESULT。

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v23 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据/候选留本地分支 `day-v23-deepseek`（HEAD `8e20d39`），未推送/未发布；由 Codex 本地联审合并、用户转发分发。
