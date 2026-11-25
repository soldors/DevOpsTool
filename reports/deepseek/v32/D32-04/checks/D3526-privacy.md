# D3526 · 外部树/事件负载/日志不暴露草稿与凭据 — PARTIAL
本侧（DeepSeek provider 视图与事件计划）：PASS
- `TestV32UIANoDraftOrCredentials`：发布视图与属性计划的 name/oldName/newName 均不含草稿正文、`password` 或凭据字面量。
- 生产/只读状态仅以「生产环境/只读连接/执行目标」名称暴露（D3528）。
外部实测（本组 PARTIAL 原因）：
- `--dump-tree` 得到的 **ct=50033(Pane)** 节点 name 直接是 SQL 草稿全文（见 D3507-dump-tree.log / D3526-finding-draft-leak.md）。
- 该节点来自**内嵌 Scintilla 原生子窗**的窗口文本（WM_GETTEXT 返回文档内容），不是本线发布的 provider 视图；
  修它需要改变原生子窗托管方式（包裹层窗口 + 自绘可访问名）或拦截 legacy IAccessible 桥，属公共窗口过程/主窗口结构范畴。
处置：作为跨线问题交 Codex（已附最小复现与建议方案），本线 provider 侧保持无草稿暴露。
复跑：`uia_receiver_x64.exe --dump-tree <pid>` 后检查是否仍有含 SQL 正文的节点。
<!-- reopen 3526 -->
