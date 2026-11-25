# D49 · 真实中文输入法 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D49-env.txt

## 结论

- 注入层：IME 组合按 `inputTarget` 隔离提交（D18 `TestN30IMEFieldIsolation`）、提交一次/取消（D18）已验——合成消息与真实输入分别记录。
- **真实微软拼音（组合/候选锚点/切换查找/提交）需专用桌面 + 真实输入法**；本会话桌面共用、无独占前台 → 真实输入 **PARTIAL**（不借注入冒充真实）。

## 实际环境

- Win11 build 26300；已装微软拼音；桌面共用。见 `checks/D49-env.txt`。

## 已验

- 注入层字段隔离/提交一次/取消（D18 checks/D18-imeiso.log）。

## 缺什么 / 补测

- 专用前台：编辑器/查找/筛选间切焦点时候选锚点、组合→候选确认→Esc→切标签→回焦；记录真实输入序列/最终文本/选区/焦点/DPI。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30IMEFieldIsolation|TestD20ImeCommitOnceNoDup' -v   # 0（注入；真实待前台）
```
