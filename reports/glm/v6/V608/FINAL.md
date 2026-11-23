# V608 · G351–G380 最终报告（资产管理和连接表单可靠性）

## 环境

- 分支 `v6-glm`；起 `v6-V608-start`（= V606-end 316e5d2）→ **终 `v6-V608-end`**；Windows 11 + Demo/隔离配置样本
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**

## 本包产品改动（GLM 所有权内）

| 文件 | 改动 |
| --- | --- |
| `ui_v6_modules_assets_forms_windows.go`（新增） | `connDialogValidate`（名称/主机/端口/库/凭据/TLS 统一反馈）、`connDialogSummary`/`connDialogProdHint`（只读/生产口径与资产徽标一致） |
| `ui_v6_modules_assets_forms_windows_test.go`（新增） | 10 回归 |
| 卡片分页 | 集成版已提供（asset-page 已接线），本包复验不重复实现 |

## 30 轮要点

- G351–G355：状态清点、三类资产样本、空分类入口、筛选保持、检查点
- G356–G360：同名 #N 区分、长名裁剪、紧凑列数/选中保持、按 ID 开查询/编辑、只读/生产口径、四主题/紧凑/DPI 截图
- G361–G365：表单字段顺序（demo/live）、**统一校验修复**（connDialogValidate：必填/端口 1-65535/库/凭据/TLS 枚举）、密码 • 遮蔽不回显、测试/保存状态归属（saving/tested 阻断重入，编辑时取消测试）、失败夹具
- G366–G370：保存/打开/更新不改格式（内部套件）、隔离目录回滚证据（apicfg/assets 原子写 + D62/D58）、旧数据空字段/长地址/不可用反馈
- G371–G375：Tab/Enter/Esc 顺序与可见控件一致、缩放/主题模态边界、首页/末页命中、跨线清单（G374）、截图
- G376–G380：全量门禁、已绑定 SQL 会话与资产打开关系、存量格式未变、待验单列、结项

## 命令与退出码

`go test ./cmd/opstool/` 0；`go test ./...` 0（16 包）；`go vet ./...` 0；`-smoke`/`-paintprobe`/`-keyboardprobe` PASS；`internal/core/{assets,credentials,apicfg}` 0。

## 截图

shots/assets-{light,dark,compact,dpi120}.png + batch.ps1。

## 待验

| 项 | 类型 |
| --- | --- |
| `connDialogValidate` 接入 Demo 保存 + demo 资产 id 改 NewID | Codex（G374 #1，随 diff 审阅） |
| 连接弹窗中文 IME 实输、真实 DPI、真实连接 | 实机/授权环境 |
| SQL asset-open 会话创建 | 合并后 E2E（需 pane 基建） |
