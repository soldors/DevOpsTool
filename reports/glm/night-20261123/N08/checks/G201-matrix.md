# N08 · 检查记录汇总（G201/G210/G215/G225/G229）

## G201 · 有数据来源的状态与可恢复操作清单

| 模块 | 状态 | 数据来源 | 恢复操作 |
| --- | --- | --- | --- |
| API | pending（发送中） | mock/live 发送 | 请求行「取消」 |
| API | 失败/超时/取消响应 | mock 模式或 live 错误分类 | 「发送」重发；切换请求/环境 |
| API | 缺失变量 | URL {{var}} 与环境变量比对 | 补变量或切环境 |
| API | 空集合/无环境 | apicfg store / demo 种子 | 新建集合/请求（空侧栏入口已补，G202） |
| SSH | connecting/awaitTrust/disconnected/failed | mock 或 fxtest 回环 | 「连接」「重连」；指纹确认/拒绝 |
| SFTP | 空目录/过期目录结果/传输取消失败 | live browse + 代次守卫 | 「刷新」「上级」；下载重试 |
| 追踪/审计 | 数据空缺 vs 无匹配 | app.history（本地执行） | 重置筛选 |
| 资产 | 零资产/筛选无结果 | inventory | 「新建连接」；清除筛选 |

## G210 · N04/N06 API 未达项承接

| 项 | 承接 |
| --- | --- |
| demo mock 错误无 errKind（N04 G146） | N08 G204 验证仅错误摘要布局可用（errBadge 回退「请求失败」）；分类增强为服务层事项，不阻塞 UI |
| 下载启动需原生另存为（N04 G158 PARTIAL） | G218 状态机级覆盖取消/失败/关闭；对话框人工路径维持待验 |
| inv-kind-pick 接线（N02 G132） | 无新增；维持 Codex |

## G215 · SSH 状态来源与实际限界

- Demo：mock 会话（newSSHState 预置 1 个已连接）+ simulateSSHCommand 命令集。
- 回环：`internal/adapters/ssh` fxtest（Trust/Fingerprint/SFTP 4 测试 ok）——服务层信任/指纹/多会话/SFTP 已真实验证。
- 限界：UI 层慢连接/慢列表为固定 mock 延时（300ms/2s），无网络抖动模拟；窗口切换的物理焦点丢失未模拟（无 WM_ACTIVATE 夹具）。

## G225 · 持久化重开（现有服务能力验证）

- `go test ./internal/core/apicfg/ ./internal/core/assets/ ./internal/core/credentials/` 全 ok（原子写、版本迁移、Reload、DPAPI 凭据）。
- UI 层「关闭重开」恢复依赖服务层 Reload，无独立 UI 缓存 → 无越界缺陷；跨线缺陷：无（本轮未发现 UI 侧持久化假设）。

## G229 · 与旧 v5/N02/N04/N06 交接去重

| 异常 | 旧记录 | N08 结论 |
| --- | --- | --- |
| 空侧栏无「新建请求」入口 | 无（新发现） | **已修复**（G202，paint_api_windows.go） |
| demo mock 无 errKind | N04 G146 | 维持记录，UI 已兼容 |
| 深色 paintprobe | N02 G138 | 维持已解决 |
| inv-kind-pick/wheel/histrow/api-reqtab | N06 G199 | 维持 Codex 清单，无重复 |
| 取消语义（demo 关抽屉保留传输） | N04 G158 | 复验一致（G218），不重复记缺陷 |
