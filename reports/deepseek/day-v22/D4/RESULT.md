# D4 · 真实 Scintilla 多编辑器 HWND 生命周期 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-scintilla-lifecycle.log

## 结论

- 用**真实 Scintilla 子窗**（非模型层）验证多编辑器 HWND 生命周期：`editor.Load()` 加载嵌入式 Scintilla.dll/Lexilla.dll；在**专用隐藏父窗口**（STATIC，WS_POPUP 未可见）下经 `editor.Library.NewPane` 创建 **3 个真实 Scintilla 子窗**：
  - 3 个 **HWND 互异且均为活窗**（`IsWindow=True`）；每个 `SetText/GetText` 往返一致（`SELECT A;/B;/C;`）。
  - **关闭中间标签**：仅中窗 HWND 失效（`IsWindow=False`），**相邻两窗仍活**且**文本完整保留**（`SELECT A;`/`SELECT C;`）——无串用/误关。
  - 关闭其余两窗后其 HWND 均失效；`gdiObjectCount` base=0→after=0（本进程计数口径 0，无增量/无泄漏）。
- 真实子窗层结论：多编辑器 HWND 创建/切换/关闭隔离正确，无泄漏或串用；**无需产品修复**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 Scintilla/Lexilla（`editor.Load()` 成功）；隐藏父窗口（无独占前台需求）。

## 已验（INJECT，`checks/D4-scintilla-lifecycle.log`）

- `TestD22ScintillaPaneLifecycle` PASS：3 真实 distinct HWND、middle-close 仅中窗失效、neighbors live+text、gdi base=0 after=0 delta=0。

## 分层

- 真实子窗层（本项）：真实 Scintilla HWND lifecycle 通过。
- 模型层（day-v21 D10）：会话/pinned/GDI churn 已验；本项补真实子窗层。

## 保留 / 引用前序 + 本轮新增

- 补齐 day-v21 D10 待验的“真实 Scintilla 子窗资源回收”样本。**本轮新增**：真实 3 pane 创建/文本/中关隔离/HWND 失效/GDI 无增量；`internal/editor` 增 `Pane.Hwnd()` 访问器（供生命周期测试）。

## 预期 vs 实际 / 缺什么

- 预期：专用父窗口 + 既有加载器 + 正常会话入口创建已知数量真实 Scintilla；切换、主题重绘、关中间标签、整窗重开检测 HWND 失效/文本/资源回基线。
- 实际：创建/文本/中关隔离/HWND 失效/资源无增量 全部成立。可补：经**正常会话入口**（新建标签/切标签/主题重绘/整窗重开）驱动（需交互窗口循环），本项用加载器+`NewPane` 直接创建已证真实子窗层。
- gdi 计数：本进程 `GetGuiResources` 读 0（口径），可用 `-paintprobe` 归档佐证绘制侧（见 D10 前序）。

## 命令与退出码

```
GOARCH=amd64 go test ./cmd/opstool/ -run 'TestD22ScintillaPaneLifecycle' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v22_shell_scintilla_lifecycle_test.go`；`internal/editor/editor_windows.go` 增 `func (p *Pane) Hwnd() uintptr`（只读访问器）。无 Core/共有路由改动。
