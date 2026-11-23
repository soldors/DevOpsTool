# G3 · 跨模块真实进程关窗

## 状态：PARTIAL（真实 WM_CLOSE/Alt+F4 需前台；逐会话处理器+门禁全 PASS）
## 层级：INJECT + STATE
## 证据
| 场景 | 层级 | 结果 |
| --- | --- | --- |
| API 发送中 + SSH/SFTP 同时活动 | STATE | PASS |
| 逐会话 cancelSSHWork + API cancel | INJECT | PASS |
| SSH 门禁撤下全部命中 | STATE | PASS |
| 真实 WM_CLOSE/Alt+F4 | DESKTOP | **PARTIAL** |

## 待验
真实窗口关闭（顶栏关闭按钮/Alt+F4）需交互桌面；处理器测试全覆盖。
