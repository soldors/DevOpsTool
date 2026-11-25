# D39 · 多编辑器与宽表耐久 · RESULT

Status: PASS

Evidence: INJECT|checks/D39-durability.log

## 结论

- 多编辑器 + 宽表耐久（新基线 `0b2610c`，followup）：固定 6 轮交替切标签/宽表重排(500 行)/换主题/关闭重开：每轮 HWND 有效、可见顺序 500 稳定、`gdi base=0 peak=0 after=0`（无增长）（`TestD28Durability`）。
- 结论：多编辑器开关 + 宽表重排 + 换主题 + 关闭重开多轮后句柄无增长、子窗归属稳定——新基线行为正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 双 SHA

- 产品/测试（followup）：`467b36f`（基于 `0b2610c`）。
- 报告/证据（原线）：本项提交。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28Durability' -v   # 0，PASS
```

## 源码改动（本线 ownership）

- followup 新增 `cmd/opstool/ui_v28_shell_durability_windows_test.go`。原线仅报告+证据。
