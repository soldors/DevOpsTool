# D2 · 编辑器查找、选区与语句执行 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D2-find-selection-tests.log

## 结论

- 编辑器查找（Ctrl+F 语义）与选区执行的核心逻辑以 INJECT 实测 PASS：含中文/注释/带引号分号的两语句 SQL——查找匹配（大小写不敏感、UTF-8 字节边界合法、中文占 6 字节）、上下个匹配**环绕**、光标/选区**定位到正确一条语句**（引号内分号不误切）、**两会话文本与执行语句归属互不串**。
- **真实前台键盘 Ctrl+F / 上下个匹配 / Esc / Ctrl+Enter 走查** 与 **真实中文 IME 组合中 Enter 与执行分离** 需独占授权前台 + 真实 IME 环境；本机无独占授权且无真实 IME，故该前台/IME 路径 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。无独占授权前台、无真实中文 IME。

## 已验（INJECT，`checks/D2-find-selection-tests.log`，8 PASS）

- `TestD2FindWrapAndUTF8`：`-- 订单状态\nSELECT id FROM orders WHERE status='已支付;待发';\nSELECT 2 FROM x WHERE note='a';` —— `findMatches("SELECT")`=2（引号内分号不误切）、各匹配 `utf8RangeValid` 合法；`findStep` 前后**环绕**；中文 "状态" 匹配 UTF-8 边界合法。
- `TestD2StatementAtCursor`：`sqltext.SplitAll`=2 语句；光标在第一/第二语句内分别 `Locate` 到对应语句；选区命中第二语句整段→定位第二语句；两语句文本互异且各含自有关键字（orders / x）。
- `TestD2TwoSessionAttribution`：会话 A("SELECT 'A';") SELECT=1、会话 B("SELECT 'B'; SELECT 'B2';") SELECT=2；B 第二语句定位只含 B2 不含 A（跨会话不串）。
- 复用 `TestV705FindMatchesUTF8ByteRange`/`TestV705UTF8RangeRejectsSplitRune`（UTF-8 边界）、`TestV605FindStepWrap`（环绕）、`TestV906*`（分页/复制安全）。

## 保留 / DevTools 适配（R05）

- 参考 DevTools R05。
- 本项落点：`cmd/opstool/ui_v6_sql_find_windows.go`（`findMatches`/`findStep`/查找条开合/`clearFindSelection`/`restoreEditorFocusIfSQL`）、`paint_sql_windows.go paintFindBar`、`internal/core/sqltext`（`Locate`/`SplitAll` 语句切分含注释/引号/dollar-quote/UTF-8 偏移）、`ops_windows.go runCurrent`（选区/整段 SQL 选择与校验）。行为符合预期，未见缺陷。

## 预期 vs 实际

- 预期：两会话输入含中文/注释/带引号分号 SQL，Ctrl+F、上下个匹配、Esc、Ctrl+Enter 走正常入口；IME 可用时确认组合中 Enter 与执行分离；保留查找前后 UTF-8 选区与提交语句归属。
- 实际：查找/环绕/UTF-8 边界/语句定位/跨会话归属全部满足（INJECT）；**真实前台键盘与真实 IME 组合 Enter/执行分离未取得**。

## 失败条件 / 缺什么

- 缺：① **独占授权前台**（真实 Ctrl+F / ↑↓ 匹配 / Esc / Ctrl+Enter 键盘走查）；② **真实中文 IME**（组合中 Enter 确认词 vs Ctrl+Enter 执行的分离）。

## 补测步骤

1. 独占前台启动，两会话各输入含中文/注释/`'a;b'` 的 SQL。
2. 编辑器内 Ctrl+F → 输入中文查找词 → Enter 下个/Shift+Enter 上个（环绕）→ Esc 恢复原选区与焦点；截图 + 选区字节范围。
3. Ctrl+Enter 仅执行当前光标语句（对照 `sqltext.Locate` 结果）；切另一会话重复，确认结果归属不回串。
4. 真实微软拼音：组合中按 Enter 确认词（不触发执行），组合结束后 Ctrl+Enter 才执行；记录 IME 版本。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD2FindWrapAndUTF8|TestD2StatementAtCursor|TestD2TwoSessionAttribution|TestV705FindMatchesUTF8ByteRange|TestV705UTF8RangeRejectsSplitRune|TestV605FindStepWrap' -v   # exit 0，8 PASS
```

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v15_sql_findexec_windows_test.go`（3 用例）；不改产品行为、不改共享路由。
