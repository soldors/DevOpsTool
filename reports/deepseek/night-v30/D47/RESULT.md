# D47 · 独立 Win10 初次打开 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D47-env.txt

## 结论

- 标准 x64 候选（源码同 SHA，D29）：`dist/ops-win-x64.exe` PE x86-64 SHA256=`550F9663AF5398E0FD64499B71C538F5CB2DDCC3C76AC364E97BFBB3083D14C4`，当前机 `-smoke` exit0。
- **独立 Win10 目标机默认居中/拖动/最大化还原/编辑器/主题**需目标环境；本会话无 → **PARTIAL**。

## 实际环境

- 当前机 Win11 build 26300；无独立 Win10 目标机。

## 缺什么 / 补测

- 拷 x64 候选到 Win10 → 冷启默认居中/拖动/最大化还原/编辑器/主题 → `winver` 记系统版本。

## 参考（R09 目标机）

- 参考 R09 初次打开；采纳：居中/拖动/最大化/主题待验。

## 命令与退出码

```
go build -o dist/ops-win-x64.exe ./cmd/opstool   # 0（D29）
```
