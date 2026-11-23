# V802 · G561–G590 最终报告（API URL 定位编辑与草稿恢复）

## 环境
- 分支 `v8-glm`；基线 `v8-ui-baseline`（9fbe2c6，含 v7 合并 ae96c89 ✓）；起 `v8-V802-start` → **终 `v8-V802-end`**
- 30 轮：**29 PASS + 1 PARTIAL（G580 前台 E2E）+ 0 BLOCKED**

## 用户可见差异（补齐 v7 G423）
1. **URL 点击定位**：点击 URL 行内任意位置 → 光标落在最近 UTF-8 rune 边界（GDI 字形宽度映射，真实内存 DC 验证）。
2. **中间插入/退格/Delete**：打字与 IME 提交在光标处插入，退格删光标前一 rune；组合字符按 rune 不拆分。
3. **Home/End/左右键**（处理器直测；键位接线待 Codex）。
4. **横向可见窗口**：光标移出视野自动滚动；绘制只画窗口内文本（fitRunes 拟合）。
5. **每请求光标恢复**：工作稿携带 urlCaret/urlView，切换请求后光标回到原位置。
6. 参数写回后光标夹取；196lp 窄面板主操作命中保持。

## R02 出处
沿用 v7 采纳（ID 身份/发送快照/显式保存）；本包新增「点击定位」为 DevTools 原生输入的 GDI 等价实现（无每页控件，用数据态光标）。

## 命令与退出码
`go test ./cmd/opstool/ -run TestV802 -v` 0（11 项）；全量 `go test ./...` 16 包 0；`go vet` 0；探针 ×2 PASS。

## 截图
shots/api-{light,dark,compact,dpi125}.png（batch.ps1）。

## 待验
- 前台鼠标点击→光标→打字 E2E（处理器/映射已直测；真实命中接线 = Codex 把 mouse x 传入）。
- 真实设备深色 125%/150%。
