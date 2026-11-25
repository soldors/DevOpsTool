# D3507 · 显式启用实验模式后外部枚举根与授权子树
命令：`dist\v32-x64.exe -size 1200x800 -uia-experimental` + `uia_receiver_x64.exe --dump-tree <pid>`
实测（checks/D3507-dump-tree.log，exit=0）：
- `ROOT name="OpsTool 工作台" ct=50032 rt=[42,1443716] bounds=[287,176,1420,843]`
- 10 个 CHILD：模块页签 `SQL 工作台/API 调试/SSH 终端/SQL 追踪/审计记录`（ct=50019，rt=[42,1443716,4,1..5]）、
  编辑器/工具栏等（rt 前缀 `[42,3344690…]`）。
- 结论：外部客户端可从 ElementFromHandle 枚举根与授权子树，RuntimeID 完整。
