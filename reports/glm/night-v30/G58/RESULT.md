# G58 · 候选验收脚本离线走查 · RESULT

Status: PASS

Evidence: BUILD|checks/G58-candidate-verification.log

## 结论（G59 修正后源码构建候选）

- **源码 SHA**：`315cf92`（G59 路由审计验证修正后）→ 补交 `e0bc67`（G59 路由审计修复后）
- **x64 候选**：PE32+ for MS Windows 6.01 (console) x86-64。SHA256=`f56aa419…e9b5f`
- **x86 候选**：PE32 for MS Windows 6.01 (console) Intel i386。SHA256=`9a58cb9e…f2b549`
- **冒烟**：`-smoke` → "PASS Win32 GDI" exit 0
- 构建命令：`go build -o candidate-x64.exe ./cmd/opstool` + `GOARCH=386 go build -o candidate-x86.exe ./cmd/opstool`

## 系统与架构

Windows 11 build 26300 x64、Go go1.26.1。x64/x86 双架构构建均通过。
