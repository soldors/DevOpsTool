# G9 · 追踪耗时阈值和缺省值 · RESULT

Status: PASS

Evidence: INJECT|checks/G9-run.log

## 结论

从真实本地审计文件（audit.Open + Append 7 条种子）产生记录，经 initLive 载入追踪页：

- **实际耗时原值**：99/100/101/500/501ms 与零耗时记录逐条保持毫秒原值（Duration 经 durationNanos 往返）。
- **边界判定**：traceRows 按 `elapsed ≥ threshold` 收敛——阈值 100 → 4 行（99 被排除、100 恰含）；阈值 501 → 1 行（501 恰含）；阈值 0 → 6 行（零耗时含）。
- **模块限定**：API 模块记录（900ms）不入追踪（module=SQL 限定）。
- **匹配条数与排序**：搜索 boundary-501 → 1 条；阈值+搜索叠加 → 0 条；initLive 最新在前（零耗时记录为追踪首行）。
- **缺省值/部分无耗时**：零耗时记录 elapsed=0、rows=0 原样保持，阈值 0 时可见、阈值提升后被排除（不误判为缺省）。
- **两种前台状态**：明/暗主题 headless 绘制均无 panic；追踪详情开→关状态切换正常。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G9TraceThresholdDefaults' -v` → exit 0（见证据日志）。

## 补测条件

长列表详情身份沿用 night-v15 G3 证据（本轮 7 条种子未复测 500 条翻页，标明引用）。
