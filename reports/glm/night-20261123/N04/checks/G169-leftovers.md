# G169 · N02 遗留、N04 范围、实机缺项与 Codex 最小接线

## N02 遗留（进入 N04 的状态）

| 项 | N02 状态 | N04 处置 |
| --- | --- | --- |
| G132 资产分类/环境行 dispatch 未接线 | PARTIAL | G131 复现 + G165 相邻语义复核；仍待 Codex |
| 资产卡片滚轮路由缺失 | 建议 | G133/G164 以筛选恢复替代验证；建议维持 |
| 深色 paintprobe 基线 FAIL | 已消除 | G138/G168 三连 PASS 确认，归因页头移除 |
| 8 个共享文件 gofmt 噪声 | 跨线待裁决 | 无变化，维持 Codex |

## N04 范围内新增发现

1. **demo mock 错误响应无 errKind**（G146）：errBadge 回退「请求失败」；live 桥才有 ErrorKind 分类——行为差异记录，非阻塞。
2. **下载启动需原生另存为对话框**（G158 PARTIAL）：headless 不可自动化；进度/取消/迟到事件语义已用构造态覆盖。
3. **newSSHState 预置 1 个已连接演示会话**（测试发现）：测试需 nightResetSSH 清场——产品行为正常（首启可用）。
4. **连接弹窗真实动作集**（G165）：conn-{field,env,tls,readonly,save,test}——修正 G106 时代的动作清单理解。

## 实机缺项（全线维持）

- Win7/10/11 实机、RDP、IME、辅助技术、真实 125%/150% DPI：缺目标系统与交互桌面会话。
- 替代证据：`-forcedpi 120/144` 锚点等比测试（G166）+ 截图（N02 dpi 组）；探针覆盖键鼠链路。

## Codex 最小接线清单（累计）

1. `interaction_windows.go` dispatch：`inv-kind-pick` / `inv-env-pick` 各 1 case（N02 G132）。
2. `onMouseWheel`：资产网格滚动路由（建议 `asset-grid-scroll`）。
3. 共享文件 gofmt/CRLF 噪声裁决（v5 遗留）。
4. 深色 paintprobe 归因复核（N02 G138，可选）。
