# D10 · 候选取证的证据对照 · RESULT

Status: PASS

Evidence: BUILD|checks/D10-candidate-index.tsv
Evidence: INJECT|checks/D10-evidence-index.md

## 结论

- 复用候选构建表，在 day-v18 合并基线上构建 **标准/Win7 × x64/x86 四候选**，分开登记**完整 SHA256、PE 架构、当前机 LOCAL 冒烟退出码**，并生成可读回的证据索引（`D10-evidence-index.md`），把每个已验证文件与"当前机 LOCAL 实测"+“目标机 TARGET 缺项”逐条绑定。所有四候选当前机 `-smoke -render gdi` exit 0。
- 目标机（独立 Win7 SP1 / Win10）TARGET 实跑仍缺（单列，不并入 LOCAL）。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + Win7 补丁 Go。无独立目标机。

## 候选索引（`checks/D10-candidate-index.tsv`）

| 文件 | PE | SHA256 | 当前机冒烟 |
| --- | --- | --- | --- |
| dist/opstool-day-x64.exe | x86-64 | 128E663B52EA795FA77499F8849047CB05FF14A80CD57A7BEAEEE1DCEFE12445 | exit 0 |
| dist/opstool-day-x86.exe | i386 | A79A9EBD9223A088A9ED2A25FA1E57B55FC308A08962B269ADB1B3DB21166FD6 | exit 0 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 567F8F58EA96C3391CA134BBF049B5347AEBB45C2EBDD76BB7EB8BF49892A61C | exit 0 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | 285A565AF5D6E7286715721191D845746C2C1054B5224DA30BE724443ADB7562 | exit 0 |

## 证据绑定（`checks/D10-evidence-index.md`）

- 标准 x64/x86：当前机 LOCAL 冒烟 PASS（本表）；目标 Win10/真实桌面 TARGET = 缺项（D6 手测包交测试员）。
- Win7 x64/x86：当前机 LOCAL 冒烟 PASS（本表）；目标 Win7 SP1 x86 TARGET = 缺项（D3 补测步骤）。
- 显示环境：当前机 Win11 26300 DPI96/双屏均96；真实目标 DPI/字体 = 缺项（D5/D10 前序）。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v14 D6 / v17 D5/D10 候选采集。**本轮新增**：在 day-v18 合并基线上重建四候选并取新 SHA256（源码变化致 SHA 变化），形成可读回的证据索引与逐条绑定。

## 预期 vs 实际

- 预期：复用候选表，标准/Win7 与 x64/x86 分开，核对完整哈希、显示环境、最终实测路径；可读回索引把已验证文件与各机实测/缺项逐条绑定。
- 实际：四候选 SHA256/架构/当前机冒烟 + 可读回索引与绑定 全部提供；目标机 TARGET 缺项单列。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
# 四候选 -smoke -render gdi 均 exit 0（LOCAL）；SHA 见 checks/D10-candidate-index.tsv
```

## 源码改动（本线所有权内）

- 无产品源码改动。交付：`checks/D10-candidate-index.tsv`、`checks/D10-evidence-index.md`。
