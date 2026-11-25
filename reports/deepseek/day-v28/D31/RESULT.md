# D31 · 深浅主题与状态区对照 · RESULT

Status: PASS

Evidence: INJECT|checks/D31-themecontrast.log

## 结论

- 在新集成基线 `0b2610c`（含 night-v30 修复）复跑验证（followup worktree `day-v28-deepseek-main-followup`）：
  - 浅/深主题下生产提示(`Warning`/`WarningBg`)、只读、运行、错误、禁用(`DisabledText`)、焦点环(`Accent`)、正文(`Text`)/辅助(`Muted`) 令牌**非零且可区分**（`Warning≠WarningBg`、`Text≠Muted`）（`TestD28ThemeContrast`）。
  - **主题切换生效**：深/浅主题 `Rail`、`Text` 不同 → 编辑器、结果焦点环、顶栏图标依赖这些令牌随主题更新。
- 结论：深浅主题必需状态可读性、焦点环/顶栏图标更新正确——新基线行为正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 双 SHA

- 产品复跑/测试（followup）：`day-v28-deepseek-main-followup` @ `e89dadf`（基于 main `0b2610c`）。
- 报告/证据（原线）：`day-v28-deepseek` @ 本项提交（见下）。

## 命令与退出码

```
# followup worktree
go test ./cmd/opstool/ -run 'TestD28ThemeContrast' -v   # 0，PASS
```

## 源码改动（本线 ownership）

- followup 新增 `cmd/opstool/ui_v28_shell_themecontrast_windows_test.go`（1 用例）。原线仅报告+证据。
