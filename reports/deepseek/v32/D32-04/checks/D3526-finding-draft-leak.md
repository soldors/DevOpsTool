# 发现（交后续轮次与 Codex）：UIA 编辑器节点 Name 暴露草稿正文
外部 dump（D3507-dump-tree.log）显示：编辑器节点的 `name` 直接是当前 SQL 草稿全文（含多行 SQL），
与 D3526「外部树/事件负载不得暴露草稿与凭据」冲突。
建议：编辑器节点 Name 使用稳定标签（如 "SQL 编辑器"），正文通过 TextPattern/ValuePattern 按需暴露；
若必须暴露文本，至少截断并去敏。归属：`ui_v11_a11y_view/v20_a11y_publish`（DeepSeek 所有权），本轮后续修。
