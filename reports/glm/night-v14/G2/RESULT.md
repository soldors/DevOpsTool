# G2 · API 请求真实编辑与重开

## 状态：PARTIAL（鼠标点击需前台；保存/重开/回环全 PASS）
## 层级：LOOPBACK + DISK
## 证据
| 场景 | 层级 | 结果 |
| --- | --- | --- |
| 两条同名不同 ID 保存→重开读回 | DISK | PASS |
| 回环 GET /first | LOOPBACK | PASS |
| 回环 POST /second | LOOPBACK | PASS |
| URL 点击定位光标 | DESKTOP | **PARTIAL** |

## 待验
URL 鼠标点击定位需交互桌面（apiURLEditAt 已接线，需 mouse handler 传入 relX）。
