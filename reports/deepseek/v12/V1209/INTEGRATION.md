# V1209 · INTEGRATION（Windows 发布候选与 SQL 端到端终验）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 分级 |
| --- | --- | --- | --- |
| V1201 | v12-V1201-start 964c3d6 | v12-V1201-end f7b2ea6 | 40 PASS / 10 PARTIAL |
| V1203 | v12-V1203-start f7b2ea6 | v12-V1203-end f7df0bd | 45 PASS / 5 PARTIAL |
| V1205 | v12-V1205-start f7df0bd | v12-V1205-end aeccc15 | 45 PASS / 5 PARTIAL |
| V1207 | v12-V1207-start aeccc15 | v12-V1207-end f211ada | 43 PASS / 7 PARTIAL |
| V1209 | v12-V1209-start f211ada | v12-V1209-end（本包 HEAD） | 37 PASS / 13 PARTIAL |
| 合计 | | | 210 PASS / 40 PARTIAL / 0 BLOCKED |

## 全量源码改动（本线 v12-deepseek，相对 v12-ui-baseline=964c3d6）

- 无新增生产源码（v11 已交付 Go UIA 子树/Invoke/汇编 point ABI，由 Codex 集成于 9adbbdf）。本线五包以真实入口/外部客户端/回环/构建复核，证据在 `reports/deepseek/v12/`。

## 四候选（同一源码 HEAD）

见 FINAL 表；标准 x64/x86 + Win7 x64/x86（补丁 Go）；当前机 GDI 冒烟全 PASS。

## 端到端复验

```powershell
go build ./...; go vet ./...; go test ./...
scripts\build.ps1 ; scripts\build.ps1 -Win7 -GoExe 'D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe'
dist\opstool-v12-x64.exe -smoke -render gdi
pwsh -NoProfile -File tasks\long-run-v11\check-uia-fragments.ps1 -X64 dist\opstool-v12-x64.exe -X86 dist\opstool-v12-x86.exe
$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v
```

## 发布阻塞 / 待 Codex

- 仅待目标实机：Win7 SP1、Win10 独立、真实 125%/150%、RDP、跨屏/负坐标、系统剪贴板。
- UIA 默认启用与扩大覆盖仍由 Codex 裁决（当前默认关、GDI 回退；实验 `-uia-experimental` 子树+Invoke 已跨进程验证）。
