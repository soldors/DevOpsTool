# D3590 · 已有模型与真实客户端结果的边界与复现入口 — PASS(SOURCE)
| 结论类 | 来源 | 边界 | 复现入口 |
| provider 逻辑（计划/身份/释放） | 单元测试（TestV32UIA*） | 不含真实 COM | `定向运行 TestV32UIA 前缀用例` |
| 真实外部事件（属性/结构/焦点） | 接收器 x64/x86 | 参考窗口或产品实例 | `uia_receiver_*.exe <class> <pid> [--invoke]` |
| 产品树/坐标 | `--dump-tree` / `--from-point` | 需 `-uia-experimental` | 同上 |
| 资源 | 进程内 paintprobe / 外部 GetGuiResources | 外部口径本机返回 0 | `-paintprobe`；`gdi_probe.ps1` |
原则：模型结论只能证明状态机；真实客户端结论需给出订阅成功、源 pid、计数与退出码。
<!-- group8 -->

<!-- g8b -->
<!-- handoff 3586 -->
