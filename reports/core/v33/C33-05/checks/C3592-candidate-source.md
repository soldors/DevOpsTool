# C3592 候选构建源码与冒烟收件

- 源码提交：`c72134ad82aaf1e833cd83b3c73ad69329433ff2`
- 分支：`v33-core`
- 工具链：`go version go1.26.1 windows/amd64`
- 构建参数：`GOOS=windows`、`CGO_ENABLED=0`、`-trimpath`
- 入口：`./cmd/opstool`

| PE | 架构 | 本地候选 | SHA256 | 实际冒烟 |
| --- | --- | --- | --- | --- |
| PE32+ | AMD64 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-05/opstool-amd64.exe` | `450ce0cdd34482c655deac3cb72986fc8df4f61ff4e45b97a22490e1eaac630c` | 退出 0 |
| PE32 | x86 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-05/opstool-x86.exe` | `d135ba5fb9645eaafdf94b255775f5443a8a6b4e35193e6a0da1d30e34767cde` | 退出 0 |

两个候选均实际输出：

```text
PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed
```

原始输出见 `C3592-smoke-amd64.txt`、`C3592-smoke-x86.txt`。可重跑构建输入：

```text
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o "D:/Codes/DevOpsTool/.cache/v33-core-build/C33-05/opstool-amd64.exe" ./cmd/opstool
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -trimpath -o "D:/Codes/DevOpsTool/.cache/v33-core-build/C33-05/opstool-x86.exe" ./cmd/opstool
```

候选未推送、合并或部署；后续提交仅增加本包报告、联调夹具和交接文件，不改变本次候选的生产代码。
