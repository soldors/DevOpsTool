# D3597 · 跳过 / 零匹配 / 已执行 / 间歇失败的原始记录核对
- 跳过（10 处）：`go test ./...` 的 skip 事件全部来自环境门控（live 回环需 OPSTOOL_PG_LIVE、编辑器加载失败跳过、UIA 计数不可用等），
  未把 skip 计为 PASS；本线 PASS 只引用 run+pass 的具名用例。
- 零匹配：本包定向命令均带明确 `-run` 过滤，执行前已核对测试名存在；无“零匹配仍记 PASS”的记录。
- 已执行：D3591–D3595 的证据均引用文件，可直接重跑；D3596-full-json.log 保存全量事件。
- 间歇失败：本会话曾见 D32-01 早期 `paintprobe delta=1`，已定位为合并修复引入并修复（D3389-regression.md），修复后连续 PASS。
