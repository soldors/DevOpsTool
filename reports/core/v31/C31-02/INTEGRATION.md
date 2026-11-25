# C31-02 INTEGRATION · SQL 分词与方言接线

## Core 变更面

- `internal/core/sqltext/sqltext.go`：可选词法诊断，不改 `SplitAll/Locate` 语句返回。
- `internal/core/sqltext/v31_sqltext_test.go`：50 轮中的纯扫描、属性、性能、回归语料。
- `internal/adapters/postgres/v31_sqltext_live_test.go`：PG15.3/PG16.3 实际方言与只读边界。
- 报告与证据：`reports/core/v31/C31-02/`。

## 兼容性与影响

- 公共函数签名未变；`Diagnose` 是新增 API。
- 现有编辑器继续使用 `SplitAll` + `Locate`，无需修改即可保持原行为。
- 诊断不会自动阻止执行，也不会把未闭合片段拆成多条。
- psql、U&、COPY 协议、过程体语义未扩大支持；NBSP 保留原字节。

## Codex / DeepSeek 接线建议

1. DeepSeek 使用 `checks/C3193-deepseek.md` 的字节选区最小例。
2. 如需提示，调用 `Diagnose` 展示 `Kind/Start/End/Message`；不要用诊断替代完整 SQL 解析。
3. 保持反向选区“不交换”的现有契约，除非产品另行裁决。
4. 合并后复跑 sqltext 全包、live 标签编译和 PG15/PG16 真库矩阵。

## 验收状态

- `status.ps1 -Package C31-02 -RequireCheckpoint`：50/50 PASS。
- 包末 `-RequireComplete` 在 end 标记建立后执行。
- amd64/x86 只声明编译与语料摘要一致，不声明桌面运行期冒烟。
