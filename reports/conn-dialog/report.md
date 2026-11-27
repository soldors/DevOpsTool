# 「新建只读数据库连接」弹窗：5 项修复交付

分支 `codex/deepseek-sql-editor`（本轮继续在该任务分支提交），工作树 `D:/Codes/DevOpsTool/.cache/long-run-v4/codex-integration`。

## 1. 输入光标（Caret）
- 自绘单行输入框新增 `caret`（rune 索引）+ `caretVisible` 状态与 `SetTimer` 闪烁（周期取 `GetCaretBlinkTime()`，钳制 200–2000ms）。
- 插入/退格/Delete 均按 rune 语义在光标处编辑；点击输入框用 `GetTextExtentPoint32W`（经 `textWidth`）逐字符测量，取最近字符边界定位插入点。
- 获得焦点（`WM_SETFOCUS`/点击/Tab）立即重置为可见并重新计时；失焦（`WM_KILLFOCUS`）与关闭弹窗立即隐藏并 `KillTimer`。
- 光标宽 1.5 逻辑像素（96 DPI 约 2 物理像素），高度随输入框内缩 6px。
- 证据：`TestV4CaretVisiblePixel`（在预期 X 采样到光标墨色）、`TestV4CaretRectFollowsText`、`TestV4CaretRuneEditing`。

## 2. 移除「环境」表单项
- 表单、动作分发（删除 `conn-env`）与绘制中移除「环境 / 测试环境」。
- TLS 独立成行并补齐左侧标签「TLS」（Demo 表单该行为「只读」勾选）。
- 弹窗高度改为按行数计算 `connDialogHeight`：live 表单 462，Demo 表单更矮，底部无大块空白。
- 证据：`TestV4DialogPaintHasNoEnvRow`（命中区无 conn-env，高度收紧）、截图。

## 3. 驱动下拉
- 点击「驱动」在字段正下方弹出等宽列表（GDI 绘制覆盖层，最后绘制并优先命中），选项为已接入驱动：PostgreSQL / SQL Server。
- 支持悬停高亮（`driverHover`）、点击选中、点击外部收起、`↑/↓` + `Enter` 选择、`Esc` 收起。
- 端口联动：仅当端口为空或等于旧驱动默认值时才改为新默认（5432 ↔ 1433）；用户手改端口保留。
- 证据：`TestV4DriverPortLinkage`、`TestV4DriverDropdownGeometry`、`TestConnDialogMSSQLDriver`（更新为下拉路径）、截图 `light-dropdown.png`。

## 4. 默认库可选
- `connDialogValidate` 与 `connectionInput` 不再要求默认库；占位文案「可选 · 留空则连接默认实例」。
- PostgreSQL DSN：空库回退服务器默认库 `postgres`，不产生非法参数；SQL Server 仍回退 `master`。
- 证据：`TestV4DatabaseOptional`、更新后的 `TestV608G362ConnDialogValidate` / `TestV1008G1116Validation`、`postgres_test.go` 新增空库断言。

## 5. 圆角抗锯齿
- 新增 `aaFillRoundRect` / `aaStrokeRoundRect`：走 `gdiplus.dll` 路径（`SmoothingModeAntiAlias` + `PixelOffsetModeHighQuality`，1.5px 笔宽），初始化失败自动回退原 GDI `RoundRect`。
- 输入框常规/聚焦边框、保存按钮、驱动下拉列表统一走抗锯齿路径；路径按顺时针四段弧构建（修复了初版弧序导致的右侧卷曲伪影）。
- 证据：`TestV4AntiAliasingRoundRect`（圆角像素与中心/边缘不同）、截图。

## 初次交付验证
```
go test ./... -count=1 -timeout 900s → 17 包 ok / 0 FAIL
go vet ./...                          → 0
go build ./... (amd64)                → 0
go build ./... (386)                  → 0
```
新增/更新用例：`ui_v4_conn_dialog_windows_test.go`（8 项）、`ui_v4_conn_dialog_shot_windows_test.go`（离屏截图）。

## 截图（生产绘制路径，离屏内存 DIB，96 DPI）
- `reports/conn-dialog/shots/light.png`
- `reports/conn-dialog/shots/light-dropdown.png`
- `reports/conn-dialog/shots/dark.png`
- `reports/conn-dialog/shots/dark-sqlserver.png`

## 初次交付缺项
- 光标「闪烁动画」的视觉验证需要可交互桌面；当前桌面会话锁定，仅验证到定时器接线与首帧绘制（像素证据 + 状态断言）。解锁后可直接打开弹窗人工确认。
- 键盘下拉（↑/↓/Enter/Esc）为逻辑接线 + 单元断言，未做真实按键注入。
- 物理 125%/150%/200% DPI 与真实 IME 混排输入未实测（DPI 由 `px()` 缩放路径覆盖）。

## 主线联审

- 保留已有生产资产的环境与 `verify-full`，锁定生产连接的 TLS 控件。驱动切换仅联动默认端口，主机地址由用户填写。默认库占位分别提示 `postgres`、`master`。
- 用隐藏 Win32 窗口复验 Home、方向键、Delete、UTF-16 字符输入、定时器消息、失焦和驱动下拉的按键。长文本滚动与光标共用测量边界，密码光标按遮罩字符定位。
- 全量套件 17 包通过。独立 PostgreSQL 16 回环实例验证空默认库建立只读会话，本机 SQL Server 2019 命名管道走通连接弹窗和对象浏览。386 通过窗口消息、生产 TLS 和圆角测试。
- 已更新浅色、深色和下拉截图，新增 `shots/light-dropdown-150pct.png`。截图来自生产绘制路径的内存 DIB。实体 IME、实际闪烁观感、物理缩放与 Win7 实机未验。
