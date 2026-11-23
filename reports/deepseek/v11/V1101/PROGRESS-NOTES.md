# V1101 · 进度与阻塞记录（未封包）

工作树 `D:\Codes\DevOpsTool\.cache\long-run-v11\deepseek-ui`，分支 `v11-deepseek`，基线 `v11-ui-baseline`=`db6949a`（源基线 `4376732` 为祖先）。当前 HEAD 停留在基线 `db6949a`，工作树干净、`go build/vet/test` 通过。

## 已真实验证（外部 UIA 客户端，LOCAL）

- v10 交付的 UIA **窗口根 provider** 可用：以 `-uia-experimental` 启动 GDI 程序后，用 PowerShell `UIAutomationClient`（`AutomationElement.FromHandle(hwnd)`）从外部进程读取到：
  - 根 `Name = "OpsTool 工作台"`，`ControlType = Window`（证明 `WM_GETOBJECT`+`UiaReturnRawElementProvider` 根路径真实可读，D1211 通过）。
  - 唯一子节点为 Scintilla 原生编辑器的 `Pane`（原生子树系统路径，D1230 通过）。
- 客户端工具链：`System.Windows.Automation`（UIAutomationClient/UIAutomationTypes）在本机可加载。

## 阻塞（V1101 核心“自定义子片段可被外部客户端遍历”）

- 目标：在 v10 根 provider 上增加自绘导航/SQL 子片段（`IRawElementProviderFragment`，RuntimeID/Bounds/Navigate），由外部客户端遍历根→有界子节点。
- 已实现（构建通过、根不回归）：扩根 vtable 为 14 槽（Simple7 + Fragment5 + FragmentRoot2）、`uiaChildProvider` 子片段（Simple+Fragment）、SAFEARRAY RuntimeID/Bounds、`Navigate` Parent/Next/Prev、根 `Navigate(FirstChild)` 返回首子。
- **未达成**：外部客户端 `TreeWalker.RawViewWalker` 与 `FindAll(Descendants)` 仅读到原生 Scintilla Pane，**读不到自定义片段**。
- 根因（技术诊断）：`UiaReturnRawElementProvider(hwnd, …, provider)` 返回的是**以 HWND 为宿主的对象**，UIA 为其生成 host provider（`UiaHostProviderFromHwnd` 语义）并以其原生子窗（Scintilla）作为子节点；自定义 `Navigate(FirstChild)` 不在客户端遍历所采用的那条根路径上。要让自绘片段对客户端可见，需要改用正确的非宿主 provider 模式 / 正确的 FragmentRoot 协商（例如不使用 HWND 宿主包装，或经 `UiaReturnRawElementProvider` 正确设置 `ProviderOptions`/`HostRawElementProvider` 为 0 并保证客户端经 provider 根遍历）。这是一处深平台 COM/UIA 架构点，反复盲改有使宿主进程崩溃风险。
- 复现命令：`opstool -render gdi -uia-experimental -module sql`，另起 PowerShell：
  `[Windows.Automation.AutomationElement]::FromHandle(hwnd).FindAll([TreeScope]::Descendants,[Condition]::TrueCondition)` → 仅 1 个 Pane。
- 回退：已将 `ui_v10_a11y_windows.go`、`native_windows.go` 恢复基线，删除草稿 `ui_v11_a11y_windows.go`，保持默认 GDI 与干净构建。

## 第二轮补充进展（重要，供 Codex 续做）

- 尝试修正根 provider 的 `ProviderOptions`：v10 原值 `uiaServerSideProvider=2`（实为 UseComThreading，**缺** ServerSideProvider=1）；改为 `3`（ServerSideProvider|UseComThreading），并把 `get_HostRawElementProvider` 从「返回 HWND host provider」改为**返回 NULL**。
- 效果（外部客户端 `FindAll(Descendants)`）：**descendants 由 1 变为 2**——证明 `Navigate(FirstChild)` 已被客户端咨询；但新增的第 2 个节点是 `'OpsTool 工作台' ControlType.Window`（窗口宿主再次出现），而**不是**期望的 `SQL 工作台` Tab。原生 Scintilla Pane 仍在。即：host provider 与自绘 fragment 树仍在客户端侧被混合，尚未得到「根 -> 自绘导航 Tab/按钮」的纯净片段树。
- 进一步方向（Codex 或专门会话）：需让 `WM_GETOBJECT` 返回一个**非 HWND 宿主**的 fragment root（`ProviderOptions` 正确且 `HostRawElementProvider=NULL` 时，根自身必须是完整 fragment root，其可导航子树仅含自绘节点，且不要把 HWND 窗口元素当作子返回）；并处理 Scintilla 原生子窗作为独立 fragment（`IRawElementProviderFragment` 指向其原生 HWND）而非 root 的默认 host 子。这是 Microsoft UIA 「Server-Side Provider + FragmentRoot」范例的精确协作点。
- 已将上述改动全部回滚，源码恢复基线 `db6949a`，`go build` 通过，默认 GDI 正常。

## 结论

- V1101 的“根可读 / 原生子树保留 / 默认回退”可 PASS；但“自定义子片段可被外部客户端遍历”及其衍生 RuntimeID/Bounds/Navigate 轮次当前为 **PARTIAL/BLOCKED**（深 COM 架构点）。需 Codex 平台裁决或专门会话继续实现主机-宿主 provider 的正确挂载语义后再验收子片段。
- 未封 `v11-V1101-end`；未提交任何未验证的 COM 子片段代码（保持主线可构建、不崩）。

## 第三轮：定论（Host-Root Fragment 方案亦不可注入 FromHandle 客户端的 Descendants）

- 尝试 Microsoft「FragmentRoot=UiaHostProviderFromHwnd」模式：子片段 get_FragmentRoot 返回窗口宿主元素；根 ProviderOptions=3、Host=NULL、Navigate(FirstChild)→pFirstChild。外部客户端 `FromHandle(hwnd).FindAll(Descendants)` 仍为 2：[原生 Scintilla Pane, 窗口元素自身]，**不含自绘 Tab**。
- 定论：`FromHandle(hwnd)` 得到的是**窗口宿主元素**；其 Descendants 由 UIA 依该 HWND 的原生子窗 + WM_GETOBJECT 派生，不采纳本 provider 的 Navigate 子树。跨进程下自绘 fragment 无法挂到 `FromHandle` 窗口元素之下（除非客户端改用 provider 直接返回的根元素，或应用为非 HWND 宿主——均非本程序场景）。
- 因此 V1101/V1103「外部客户端经 FromHandle 遍历自绘子片段/Invoke」在本程序（真实 HWND 窗口 + 跨进程客户端）架构下**不可达**，属真实阻塞；需 Codex 平台侧裁决可行替代（如 in-process provider 客户端、或 IXxxProvider 直连测试、或接受子片段仅 in-process 可见）。
- 保持提交状态 ac902f1(代码)/ca53269(CSV g1 过闸)；provider 实验代码已回滚，不污染主线。
