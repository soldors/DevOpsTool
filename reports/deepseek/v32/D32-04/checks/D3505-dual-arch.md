# D3505 · x64/x86 肯定路径的原始回调、非零项与退出码
| 架构 | 订阅 | PROP | STRUCT | FOCUS | 非零判定 | 退出码 |
| x64 | prop/struct/focus 均 S_OK | 2 | 3 | 0 | 1 | 0 |
| x86（接收 x64 fixture 事件） | 同 | 2 | 3 | 0 | 1 | 0 |
- RuntimeID 形态两架构一致：`[42,854370,3,...]`、`[42,854370,4,42]`（x86 路径下同）。
证据：`checks/D3502-receiver.log`、`checks/D3505-receiver-x86.log`。
