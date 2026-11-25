# D38 · 双数据目录隔离 · RESULT

Status: PASS

Evidence: INJECT|checks/D38-datadir.log

## 结论

- 双数据目录隔离（新基线 `0b2610c`，followup `day-v28-deepseek-main-followup`）：
  - 两窗口 `liveDataDir` 不同（dirA/dirB）→ **目录归属隔离**（`TestD28DualDataDirIsolation`）。
  - 各自草稿（SELECT A/B）、历史（dA 追加 "A-hist" 不出现在 dB）、候选导出路径（各在自己目录）**独立**。
  - **重开**绑定同目录归属保持。
- 结论：双数据目录/窗口/草稿/历史/导出路径隔离、重开归属正确——新基线行为正确，无产品缺陷。文件落盘与回投在真实 `-live` 服务层（Core）验证；本项模型层目录归属隔离。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；临时目录。

## 双 SHA

- 产品/测试（followup）：`c018d5e`（基于 `0b2610c`）。
- 报告/证据（原线）：本项提交。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28DualDataDirIsolation' -v   # 0，PASS
```

## 源码改动（本线 ownership）

- followup 新增 `cmd/opstool/ui_v28_shell_dualdatadir_windows_test.go`。原线仅报告+证据。
