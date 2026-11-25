# C33-01 FINAL · PostgreSQL 目录身份与分页恢复

## 结论

- 轮次 C3351–C3400：50/50 PASS，0 PARTIAL，0 BLOCKED。
- 本机隔离 PostgreSQL 15.3 与 16.3 均绑定 `127.0.0.1` 临时端口；权限、字段、双版本、恢复与资源场景使用授权回环。
- 交付稳定目录身份、分页边界、会话代次隔离、局部刷新契约、权限投影和可复跑双版本夹具。
- 未改共享 UI、公共窗口过程、依赖或全局状态；代码、证据和候选均留本地。

## 实际修复

1. **目录层与代次归属**：`internal/core/browse/browse.go:62` 新增目录层范围，`:113` 归一资产、库、schema 与关系路径；`:128` 拒绝过期代次，并按会话换代取消全部旧层。
2. **迟到取消终态**：`internal/core/browse/browse.go:289` 将显式取消、父上下文取消和新代取代统一为 canceled；即使驱动迟到返回成功，也不发布 ready 载荷。修前失败见 `checks/C3361-C3364-before.jsonl`，修后见 `checks/C3361-C3365-generation.jsonl`。
3. **会话级收尾**：`internal/core/browse/browse.go:190` 新增 `CancelSession`，可取消一个会话的全部目录层而不影响其他会话。
4. **稳定身份保持**：`internal/core/browse/browse.go:248`、`:275` 继续使用资产、库、schema、关系类型和列 ordinal 的长度前缀键；同名替换、大小写、非 ASCII 与跨资产场景均有独立回归。

## 验证

- 全量非缓存回归：16 个包通过，1,348 个命名 pass 事件（1,343 个唯一测试名），0 fail；原始日志 `checks/C3400-full-tests.jsonl`。
- `go vet ./...`：退出 0，无输出；`checks/C3400-vet.txt`。
- PG15.3/PG16.3：目录快照、权限错误、12 对象分页顺序和取消恢复一致；`checks/C3386-C3390-cross-version.jsonl`。
- 资源样本：千对象单页 27.6574ms / 378,136 分配字节；十页 259.3024ms / 1,355,896 字节；八并发峰值 7 连接、释放后 0 残留。详见 `checks/C3399-index.md`。
- Windows amd64/386 构建成功；两个候选的 GDI 冒烟均退出 0，输出 `PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`。

## 候选

构建时源码 SHA：`3d3a687ba534b98ed0df1b0fdae5136fc5c6c391`；工具链 `go1.26.1 windows/amd64`，`CGO_ENABLED=0`。

| 架构 | 本地路径 | SHA256 |
| --- | --- | --- |
| amd64 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-01/opstool-amd64.exe` | `c192c91c5ef3ca37b06942e7602777427b7879ec05ec14600e6487915b5f2aac` |
| x86 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-01/opstool-x86.exe` | `cf3048944cc367dbf540f03c8bed8cd5399090d1033d21b8d5b1d2fed84b1f33` |

候选未推送、未分发；最终 end 标签只增加报告提交，不改构建源码。

## 参考与未验条件

- DevTools R01：`internal/modules/sql_query/schema_refresh.go:146` 的 `resumeSchemaReexpand`、`:210` 的 `startNodeRefresh`，以及 `schema_paging.go:86` 的 `trimSchemaPage`。OpsTool 沿用局部刷新/父路径恢复语义，不引入参考项目 UI 框架。
- 未操作前台窗口、未生成截图、未在独立目标机运行；前台和目标机结论仍交由 Codex/用户环境验收。
- 跨机器复跑需提供 PG15.3/PG16.3 二进制，或设置 `OPSTOOL_V33_PG15`、`OPSTOOL_V33_PG16`。
