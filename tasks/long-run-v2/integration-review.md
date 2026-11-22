# 第 21–50 轮联合评审与集成

DeepSeek `e68271a` 和 GLM `3c37d60` 已合并到本地集成分支 `v2-codex-integration`，源码提交 `038f2af` 已同步至主工作区。两个交付分支和原始报告保留。Win7 与标准版候选见 `dist/long-run-v2`。 [DeepSeek 报告](../../.cache/long-run-v2/deepseek-ui/reports/deepseek/FINAL.md) · [GLM 报告](../../.cache/long-run-v2/glm-services/reports/glm/FINAL.md)

## 裁决与修复

| 项目 | 处理与证据 |
| --- | --- |
| PostgreSQL 回归 | 移除 G45 探测引用的 `pg_roles.rolreadonly` 字段，使用实际会话只读设置、恢复状态与角色权限。保留连接初始化和只读事务保护，用回环 PostgreSQL 15.3 重测连接、目录、只读、取消后重试、CSV、宽表及审计 |
| API 操作 | 新建集合和请求、草稿切换与保存可用。响应同时匹配发送任务和发起视图，切到另一请求后丢弃旧显示。API 配置损坏仅显示模块错误，SQL 工作台继续启动 |
| API 真实发送与审计 | 匿名请求走 GLM HTTP 服务及 TLS、重定向校验。审计后台按真实请求 ID 去重并更新界面，目标只保存方法与源站。未启用的受保护认证和敏感请求头在协议调用前拦截 |
| 端侧回收 | 修正两项断开测试的服务端清理时序。下载取消或服务关闭会关闭底层连接，打断阻塞读取，等待清理完成。模拟下载按发起会话与传输对象归属，完成时只显示模拟结果 |
| 字体、图标与 GDI | 保留雅黑、Segoe UI、Consolas 实际字体探测、双行目标条、浅色行号与注释增强。设置图标与点击区分别计量，线段按最终尺寸使用缓存画笔。DPI 改变和退出释放当时的绘制资源 |

## 验证

- Windows 本机 `amd64` 与 `386` 的 `go test -count=1 -timeout=90s ./...`、`go vet -tags live ./...` 通过。SSH 远端关闭用例单独重复 30 次，SFTP 取消、组合协议和回收测试在 386 重复 5 次。
- 回环真库 `go test -tags live -count=1 -timeout=45s -run '^TestLive' ./cmd/opstool ./internal/adapters/postgres` 通过。原生调用链的回环 HTTP 验收覆盖配置保存、重开、匿名发送及脱敏审计。另复测未配置凭据时无出站。
- 1024×768 GDI、D2D 各完成 3,000 次投递，防闪烁和键盘探针通过。标准及 Win7 专用 SDK 四个候选包均验证了 PE 架构，并在本机通过 GDI 冒烟。

## 仍需接线与实机

`-live` 已接 PostgreSQL 和匿名 API。受保护认证的凭据 UI、原生真实 SSH/SFTP 尚待接线验收。服务层已用回环夹具验证 SSH 指纹、终端、SFTP 目录、下载和取消。默认演示可用来检查界面操作，无实际远程连接。Win7／Win10／Win11 的目标机器、真实 DPI、RDP、中文 IME 组合与屏幕阅读器单列实机项。

原始缺陷复现、独立预审范围及测试路径见 [DeepSeek 预审](deepseek-preflight.md)。
