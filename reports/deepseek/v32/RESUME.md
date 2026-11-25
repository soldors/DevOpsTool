# DeepSeek v32 · RESUME

## 最后一已验证检查点
- 工作树 `D:\Codes\DevOpsTool\.cache\long-run-v32\deepseek-ui` · 分支 `v32-deepseek` · 基线 `1ca823b1`。
- **D32-01 / D32-02 / D32-03 已完成**（各 50/50 READY_WITH_GAPS，end `a587a79e` / `8fcf7bab` / `c2417c97`）。
- **D32-04 进行中 25/50**（PASS=22 PARTIAL=3）：D3501–D3525 已交付（外部 UIA 接收器、树枚举、坐标/FromPoint、实例隔离）。
- 最近 SHA：`6f3336c8` = 分支 HEAD（D32-04 D3521–D3525 台账）；`D32-04 start` = `c2417c97`。
- 工作树干净。

## 下一轮
- **D3526**（D32-04 第六组：事件边界与敏感信息，含 UIA 编辑器 Name 暴露草稿的修复），从 `6f3336c8` 继续。

## D32-04 已完成（D3501–D3510，全部真实外部证据）
- 原生 MTA 接收器（`tasks/long-run-v32/drivers/deepseek/uia_receiver.cpp`）x64/x86 构建，正向对照：`prop=2 struct=3 focus=0 NONZERO=1 EXIT`，退出码 0。
- 负向对照（错误 PID）：`FAIL fixture window not found`，退出码 4，无任何事件。
- 新增 `--dump-tree <pid>` 与 `--from-point <pid> <x> <y>` 模式；对产品（`-uia-experimental`）外部枚举成功：
  根 `rt=[42,1443716]`，10 个子节点含名称/控件类型/边界。

## 重要发现（待修，D3526 组）
外部 dump 显示 **UIA 编辑器节点 Name 直接是 SQL 草稿全文**（多行），与隐私要求冲突；
见 `reports/deepseek/v32/D32-04/checks/D3526-finding-draft-leak.md`。建议 Name 用稳定标签、正文走 TextPattern 按需暴露。

## 环境缺项（累计 20 项 PARTIAL + 本轮 0）
- 独占前台：实体交互、真实 IME/剪贴板/另存为、Narrator/Inspect（D32-01~03 已登记；D32-04 D3521–D3525/D3531–D3535 待办）。
- 目标机/异 DPI：D3394、D3430、D3534。
- UI 回环：注入 `OPSTOOL_PG_*` 后运行 `-tags live ./cmd/opstool -run TestLiveWorkbenchPostgreSQL`。

## 复跑命令
```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32"
go test ./cmd/opstool/ -run 'TestV32' -json -count=1
# 外部 UIA 接收器（需 VS2022 vcvars）
dist\drivers\uia_receiver_x64.exe OpsToolDay22UiaFixture <fixture-pid>
dist\drivers\uia_receiver_x64.exe --dump-tree <product-pid>
dist\drivers\uia_receiver_x64.exe --from-point <product-pid> <x> <y>
```

## 关键做法（避坑）
- 每组 5 行同一证据 SHA；组首行提交需含该组全部被引文件；同一 (路径,Test) 每包只用一次。
- CSV 观察字段禁止英文逗号（会多字段）；`uiaItem` 的稳定身份是 `key` 而非 `id`（publish 会重排 id）。
- 外部 UIA 打印中文必须 `WideCharToMultiByte` 转 UTF-8，否则按 ANSI 码页会截断整行。
- `status.ps1` 扫描包内全部提交的 ownership；改所有权外文件会使校验失败。

