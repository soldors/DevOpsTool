# C3337 · 回归目标系统文件检查

## 实际检查

- `scripts/build.ps1:1-16` 存在 `-Win7` 开关；未显式传 `-GoExe` 时拒绝构建，输出目录为 `dist/win7`，产品名为 `OpsTool-Win7`。
- `scripts/build.ps1:22-37` 强制 `CGO_ENABLED=0`、`GOOS=windows`、`GOTOOLCHAIN=local`，按 `amd64`/`386` 生成 x64/x86 EXE。
- `README.md:36-42` 记录 Win7 需匹配目标镜像补丁级别的 go-win7 SDK，手测基线为 Win7 SP1，DLL 加载依赖 KB2533623。
- 当前执行环境为 Windows 10.0.26300 amd64；本会话没有可操作的 Win7 SP1 x86 目标机，因此未生成新的 Win7 运行截图或启动证据。

## 证据范围

- 用户已提供的 Win7 SP1 x86 首轮通过记录可按原确认范围引用，但不外推为 Win7 x64、独立 Win10、RDP 或当前候选的重新实测。
- 本轮 PASS 仅表示目标系统构建入口与说明文件检查完成；当前 amd64/386 普通构建另由 C3299/C3343 证明。
- 如需当前候选 Win7 实测：在授权 Win7 SP1 x86 目标机使用匹配 SDK 执行 `scripts/build.ps1 -Win7 -Arch 386 -GoExe <patched-go>`，记录 OS build、架构、候选 SHA256、冷启/关闭再启和 DLL/Scintilla 状态。
