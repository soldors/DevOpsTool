# D36 · 剪贴板占用与重试 · RESULT

Status: PASS

Evidence: INJECT|checks/D36-clipfail.log

## 结论

- 新基线 `0b2610c` 复跑（followup `day-v28-deepseek-main-followup`）：
  - **注入 ClipboardWriter 失败** → `copyResultRowAction` 返回 false、反馈、窗口可继续操作（`TestD28ClipboardFailRetry`）。
  - **恢复后二次点击**仅写入**当前选中记录一次**（内容正确，非其他行）。
- 结论：失败反馈准确、恢复后按当前记录写入一次——新基线行为正确，无产品缺陷。系统剪贴板实测属专用会话（本项注入层）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；注入剪贴板。

## 双 SHA

- 产品/测试（followup）：`fb19a4c`（基于 `0b2610c`）。
- 报告/证据（原线）：本项提交。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28ClipboardFailRetry' -v   # 0，PASS
```

## 源码改动（本线 ownership）

- followup 新增 `cmd/opstool/ui_v28_sql_clipfail_windows_test.go`。原线仅报告+证据。
