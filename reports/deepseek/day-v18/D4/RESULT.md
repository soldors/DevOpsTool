# D4 · 中文输入法与系统剪贴板 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D4-clipboard.log
Evidence: INJECT|checks/D4-ime-clipboard-tests.log

## 结论

- **系统剪贴板链（真实，LOCAL 读回）**：用既有 `setClipboardText`(CF_UNICODETEXT) 与结果行复制路径 `copyResultRowAction`（选中行→复制）写入合成测试值，随后由**另一独立 PowerShell 进程 `Get-Clipboard -Raw` 读回**，逐字核对一致：
  - 复制结果行 → 读回 `[合成中文\t42]`（与结果单元格一致）。
  - 直接写入多行合成值 `夜测合成值行1\t中文,值\n第二行 "q"` → 读回完全一致（中文/制表/换行/引号保留）。
  - **安全边界**：仅使用合成测试值，未触碰真实业务数据；写入内存所有权由 `setClipboardText` 保证（失败分支释放 HGLOBAL，成功后系统拥有）。
- **真实中文 IME 组合输入链**：本机已装 **微软拼音（zh-Hans-CN, `{FA550B04-5AD7-411F-A5AC-CA038EC515D7}`）**；组合/提交/取消语义以 INJECT 实测 PASS；**实际在 SQL 编辑器与自绘查找框用 IME 前台组合、候选确认、失焦取消、重输入的实拍需交互授权前台**，本会话未在独占前台驱动真实 IME 键盘 → 该实链 **PARTIAL**（整体 PARTIAL 由此决定）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；已装微软拼音 IME；桌面 UNLOCKED/session 1（共用，无独占）；合成测试值。

## 已验

- LOCAL `checks/D4-clipboard.log`：`copyRowTest PASS → readback1=[合成中文\t42]`；`setTest PASS → readback2=[夜测合成值行1\t中文,值\n第二行 "q"]`（独立 PowerShell 进程读回）。
- INJECT `checks/D4-ime-clipboard-tests.log`：`TestD52ImeComposeUpdate/Commit/Cancel`（IME 组合更新/提交/取消）+ `TestD4SetClipboardSynthetic`/`TestD4CopyResultRowWritesClipboard` 全 PASS。

## 保留 / 引用前序 + 本轮新增

- 复用 night-* 的 D52 IME compose 语义与 `setClipboardText`。**本轮新增**：真实系统剪贴板经独立进程读回（含复制结果行与多行合成值），在 day-v18 合并基线上确认剪贴板写/读为实。

## 预期 vs 实际

- 预期：实际 IME 在 SQL 编辑器与查找框走组合/候选确认/失焦取消/重输入；复制合成结果行并从独立进程读回。
- 实际：**剪贴板链真实读回 PASS（LOCAL）**；IME 组合语义 INJECT PASS；**真实 IME 前台组合实拍未取得（PARTIAL）**。

## 失败条件 / 缺什么 / 补测步骤

- 缺：**独占授权前台**（驱动真实微软拼音在 SQL 编辑器/查找框的键盘组合）。补测：
  1. 独占前台启用微软拼音，在 SQL 编辑器输入中文（组合串→候选确认→提交），失焦取消组合、再重新输入核对不吞首字。
  2. 在自绘查找框同样走组合/候选/取消；组合中 Enter 确认词 vs Ctrl+Enter 执行边界。
  3. 复制合成结果行→独立进程 `Get-Clipboard` 读回（本项已验，可复跑）。
  4. 记录 IME 名称/版本、组合与提交轨迹、查找/运行边界。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD4CopyResultRowWritesClipboard' -v ; Get-Clipboard -Raw     # 0，读回 [合成中文\t42]
go test ./cmd/opstool/ -run 'TestD4SetClipboardSynthetic' -v ; Get-Clipboard -Raw             # 0，多行读回一致
go test ./cmd/opstool/ -run 'TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel' -v   # 0，3 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v18_sql_clipboard_windows_test.go`（2 用例）。无产品源码改动、无共享改动。
