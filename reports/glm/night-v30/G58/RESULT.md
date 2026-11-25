# G58 · 候选验收脚本离线走查 · RESULT

Status: PASS

Evidence: BUILD|checks/G58-candidate-verification.log

## 结论（修正后源码 SHA 构建候选）

- **源码 SHA**：night-v30 HEAD = `315cf92`（G59 路由审计验证修正后）；产品代码与 `09b5c08` 基线无 diff（night-v30 全部改动均为测试文件），故二进制 SHA256 与旧候选一致——此为**正确结果**（产品代码未变更 = 未引入回归）。
- **x64 候选**：PE32+ for MS Windows 6.01 (console) x86-64, 16 sections。SHA256=`f56aa419…e9b5f`。
- **x86 候选**：PE32 for MS Windows 6.01 (console) Intel i386, 14 sections。SHA256=`9a58cb9e…f2b549`。
- **冒烟**：`-smoke` → "PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed" exit 0。
- 构建命令：`go build -o candidate-x64.exe ./cmd/opstool`（标准 x64）+ `GOARCH=386 go build -o candidate-x86.exe ./cmd/opstool`（x86）。

## 命令与退出码

- `go build -o candidate-x64.exe ./cmd/opstool` → exit 0
- `GOARCH=386 go build -o candidate-x86.exe ./cmd/opstool` → exit 0
- `candidate-x64.exe -smoke` → exit 0
- `sha256sum` → 双架构 SHA256 落盘
