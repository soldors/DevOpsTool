# V710 · 集成契约（G531–G560）

## 范围

- start `v7-V710-start`（= V708-end）→ end `v7-V710-end`。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/ui_v7_modules_shutdown_windows.go` | 新增：sshShutdownAll（R10 并发收尾，限时聚合） |
| `cmd/opstool/ui_v7_modules_shutdown_windows_test.go` | 新增：5 回归 |
| `reports/glm/v7/V710/**` | CSV/FINAL/INTEGRATION/checks(4)/shots(10) |

## 关键接口

- `sshShutdownAll(d, timeout) error`：窗口关闭处理器（并发、按会话聚合错误、限时）。
- 复用既有：cancelSSHWork/sshLive.disconnect/onLiveBrowseState 守卫/cancelAPI（bridge close 取消）。

## 共享接线（Codex，G558 优先级）

1. WM_CLOSE/OnDestroy → `sshShutdownAll(d, 3*time.Second)`（关窗聚合）。
2. 其余沿用 v6 移交清单（V602 G285 / V606 G345 / V608 G374）。

## 复验顺序

1. `TestV710*`（关窗基线/迟到事件/不可写/门禁清点/下载完整性）
2. 五包回放：TestV702/604/606/608/610 + Followup + D60/D62/D31/D32
3. 探针 ×4 + 双架构
