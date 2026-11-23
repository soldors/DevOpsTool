# G1 · SFTP 原生另存为与断线恢复

## 状态：PARTIAL（原生对话框需前台；注入基线+断线重试全 PASS）
## 层级：LOOPBACK + INJECT
## 证据
| 场景 | 层级 | 结果 |
| --- | --- | --- |
| 注入同意下载+SHA256 | LOOPBACK | PASS |
| 注入空路径取消 | LOOPBACK | PASS |
| 注入覆盖+内容替换 | LOOPBACK | PASS |
| 慢传输断线取消 | LOOPBACK | PASS |
| 取消后无目标文件 | LOOPBACK | PASS |
| 重试成功 | LOOPBACK | PASS |
| 原生对话框前台 | DESKTOP | **PARTIAL** |

## SHA256 证据
- 基线下载: `3620598c1ba1809d7a017a00e49069a59d2adc75707bf1a08f4c6cf773e91b9e`

## 待验
原生 GetSaveFileName 对话框需交互桌面。注入路径（downloadDialogTarget）已全覆盖。
