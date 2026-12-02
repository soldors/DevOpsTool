# 最终源码 HEAD、报告与产物哈希

## 被验收源码

- 修复源码提交（冻结了全部被测脚本与夹具）：`9f4c0595ddf03baaa040b9a834133ad85d4c0027`
- 上一交付基线：`c7a73a9aca06e3dfe8c13c921477bd3a67cdecdb`
- 双工作树基线：`f47561e0859496d959a83ebae748309044d149aa`
- 本文件随证据提交追加；证据提交只增加报告和哈希，不改动 `scripts/verify*` 下的被测代码。最终分支 HEAD 以 `git rev-parse HEAD` 为准。

## 复跑结论

| 项目 | 结果 | 退出码 |
| --- | --- | --- |
| 入口级假通过回归 | 6/6 PASS | 0 |
| 工具自检 | 9/9 PASS | 0 |
| 候选独有失败证明 | `Detected=true`、`SentinelRemoved=true` | 0 |
| 同名 sentinel 冲突 | 原字节保留、拒绝运行、`proof.json` 写入成功 | 2 (BAD_INPUT) |
| 正常双工作树 quick 对账 | 15 例，13 pass / 1 fail / 1 skip；`CommonFailures=[TestV34UIAObjectDetailLabel]` | 1 |
| 含构建 full 档 | 1198 例；`CommonFailures=21`、`CandidateOnly=2`、`Unstable=16`；构建验收 `bad=0` | 3 (CANDIDATE) |

full 档的两项候选独有用例为 `TestV34ModalCancelOnReflow`、`TestV34ModalResultDetail`；`Unstable` 仅来自真实复跑状态变化。full 档中 `internal` / `go vet` 的隐藏重定向子进程在本机未暴露退出码，报告记为 `ExitConfirmed=false`，总门禁按设计不返回 0。

## 报告 SHA256

| 文件 | SHA256 |
| --- | --- |
| `gate-regression-report.json` | `68F810229A79C446076DD8F6252F4FEA25F6E5BA4BA0CC5928814E957FF71EFF` |
| `selftest-report.json` | `99D2911505ADEA9003A3497E393998441F29DCDCE9E59EEAD531EF7102FBF1B4` |
| `candidate-proof.json` | `E5EAA4EE709D4DE65FC325DBF7D4DB067453A7256C2A739D1395AAA6000628B4` |
| `proof-collision.json` | `3ADB119EFECDA0DC4C0491A1D19C6CFA8EE0C839EE3501D02F3C05DEA79AF1DA` |
| `report.json`（normal quick） | `85E93AC3D2F778DC0FAA9B0B307D22176498EE30A4E9D99DB81D13EB774CAB9D` |
| `full-build-report.json` | `5C4D00EA38EFFC32393BD5C6CCA15B8F9BA203A0DDBC48990F38C6266E7EF601` |
| `build/build-manifest.json` | `4CAEA1BF9816DD97876393BB73BE63D8832669C75CE06B095ADA50644158FCEA` |
| `build/build.log` | `45E6FAEC2030E39BC29884DF84C2EC259A04778C2734A23767A4FA8AAABD6160` |
| `build/smoke-x64.log` | `281D43346444BEA32188B8AA51379FE1860ECB601A4D7B9B513CA87E2B1D6FDA` |
| `build/smoke-x86.log` | `281D43346444BEA32188B8AA51379FE1860ECB601A4D7B9B513CA87E2B1D6FDA` |

## 双架构产物

源码 SHA `9f4c0595ddf03baaa040b9a834133ad85d4c0027`，`buildExit=0`，两份产物均为本轮新构建（mtime 变化），`-smoke -render gdi` 均 PASS。

| 架构 | PE Machine | 长度 | SHA256 |
| --- | --- | --- | --- |
| x64 | `0x8664` | 24,205,312 | `AA5075FA5F41DAC7C9AC289A966A2103A8D090304A27EDD3B9A442EB11E1F05F` |
| x86 | `0x014C` | 21,872,128 | `BFB69E4684B33F3D0EF7ECB25AA1F01FDC57C94D19C0ED4B64DD3E10663CD006` |

## 干净性

- 候选证明使用的 sentinel 已删除；同名冲突夹具的原始字节 SHA256 前后均为 `031A29DFF56A562CC7BA891CCB7E947FFB28908DE8B5914BC5452FFDC1350814`。
- 构建产物位于被忽略的 `dist/`；证据仅复制报告与清单，不含真实用户数据。
- Win7 实机、目标机手测、真实 IME/剪贴板/RDP/读屏/跨 DPI 仍未验证，不宣告通过。
