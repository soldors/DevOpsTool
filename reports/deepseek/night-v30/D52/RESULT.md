# D52 · RDP 断开后恢复绘制 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D52-env.txt

## 结论

- 确定性几何（D26 `TestN30MultiScreenGeometry` 多屏/负坐标/高 DPI）与 DPI 同帧（D10）已验，模拟与实机分列。
- **授权 RDP 断开重连后字体/分栏/光标/命中恢复**需 RDP 会话；本会话无 → **PARTIAL**（确定性几何已备，实机重连待验）。

## 实际环境

- Win11 build 26300；无授权 RDP。见 `checks/D52-env.txt`。

## 已验

- D26/D10 几何确定性（INJECT）。

## 缺什么 / 补测

- 授权 RDP：登录→断开→重连，记录重连后字体/分栏/光标/可用命中；模拟与实机单列。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30MultiScreenGeometry|TestN30DPISameFrame' -v   # 0（确定性；真实 RDP 待）
```
