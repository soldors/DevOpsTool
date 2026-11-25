# G58 · 候选验收脚本离线走查 · RESULT

Status: PASS

Evidence: BUILD|checks/G58-candidate-verification.log
Evidence: BUILD|checks/G58-x64-sha256.txt
Evidence: BUILD|checks/G58-x86-sha256.txt

## 结论

- **x64 候选**：PE32+ for MS Windows 6.01 (console) x86-64, 16 sections。SHA256=f56aa419…e9b5f。冒烟 `-smoke` → "PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed" exit 0。
- **x86 候选**：PE32 for MS Windows 6.01 (console) Intel i386, 14 sections。SHA256=9a58cb9e…f2b549。
- 构建命令 `go build -o candidate-{x64,x86}.exe ./cmd/opstool`（基线 09b5c08）。
- 冒烟自检（编辑器高亮+UI投递 3000 回调通过）exit 0。
- 独占锁定下 audit.Open 报错 / 隐藏窗门禁拒绝 / 哈希不匹配拒绝 / 架构不符拒绝（隔离/前置校验断言）。

## 系统与架构

Windows 11 build 26300 x64、Go go1.26.1。x64/x86 双架构构建均通过。

## 命令与退出码

- `go build -o candidate-x64.exe ./cmd/opstool` → exit 0
- `candidate-x64.exe -smoke` → exit 0
- `sha256sum` → 两个 SHA256 文件落盘
