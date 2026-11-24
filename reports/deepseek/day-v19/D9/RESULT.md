# D9 · 候选启动失败诊断复跑 · RESULT

Status: PASS

Evidence: BUILD|checks/D9-candidate-diag.log

## 结论

- 复用离线采集工具，在**干净临时数据目录**上验证标准 x64 与 Win7 x86 候选：
  - 标准 x64：PE=x86-64，SHA256=`EC7B22B33C176872906527F49024BA844B45D7FF67E3E0BF46AB0B45EA171A7E`，干净 temp 目录首启 `exit=0 / PASS`。
  - Win7 x86：PE=i386，SHA256=`D4A7387F7DF1FEED17344F6A705199F806BB74BC6AAA6495828F79A5E9E2F3FE`，干净 temp 目录首启 `exit=0 / PASS`。
  - **失败诊断**（截断候选 exe 模拟损坏）：进程启动失败，OS 报 `%1 不是有效的 Win32 应用程序`（launch-error）——损坏候选可被识别为启动失败，非静默。目录仅合成数据，清理按测试目录。
- 独立目标机（真实 Win7 SP1/Win10）实跑仍缺，单列（候选 SHA/首启/失败诊断已在本机采集）。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300，Arch 64；Win7 补丁 Go。合成临时数据目录。无独立目标机。

## 已验（BUILD + LOCAL，`checks/D9-candidate-diag.log`）

- standard x64 + Win7 x86：真实 SHA256 + PE 架构 + 干净 temp 目录首启 exit 0 PASS。
- failure-diag（truncated exe）：启动失败、OS 诊断 `%1 不是有效的 Win32 应用程序`（非静默、可识别）。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v18/v17 采集工具。**本轮新增**：day-v19 基线重建两候选取新 SHA（源码变化），干净 temp 目录首启 + 损坏候选失败诊断。

## 预期 vs 实际 / 缺什么

- 预期：干净临时目录验证标准与 Win7 候选文件身份、首启与失败诊断；按架构保存哈希/退出/重开；测试目录仅合成数据，独立目标机不足单列。
- 实际：两候选身份(SHA/PE) + 干净目录首启 PASS + 损坏失败诊断 成立；独立目标机实跑 PARTIAL（单列）。
- 补测：独立 Win7 SP1/Win10 目标机复跑同候选（certutil SHA 核对→首启→填结果）；本工具缺口未复现（截断 exe 已被 OS 正确拒绝）。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru   # exit 0 (std x64 / Win7 x86, clean temp dir)
# truncated exe -> launch-error: "%1 不是有效的 Win32 应用程序"
```

## 源码改动

- 无产品源码改动。证据 `checks/D9-candidate-diag.log`。
