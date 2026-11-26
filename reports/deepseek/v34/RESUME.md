# DeepSeek v34 · RESUME

## 状态
- 分支 `v34-deepseek`，基线 `v34-deepseek-baseline` = `dd161c05`（= `v34-D34-01-start`）。
- **D34-01 进行中 20/50**（PASS 20 / PARTIAL 0 / BLOCKED 0），4 个检查点已过。
- HEAD 见末行；工作树干净。

## 已交付（D34-01 前四组）
1. 新增 `cmd/opstool/ui_v34_sql_preview_windows.go`：
   - `v34ObjectMetaFor` 汇总限定名（库.schema.对象，标识符按需加引号/大小写保形）与列概览（Position/类型/可空/默认值）；
   - `v34PreviewSQL` 生成只读预览 `SELECT <列> FROM <限定名> LIMIT 100;`（不执行、不改目标）；
   - `v34PreviewPanel` 在详情里绘制语句块 + 四个入口（查看/复制/插入当前标签/插入新标签）并注册命中；
   - `v34InsertPreview` / `v34CopyPreview` 完成插入与复制（剪贴板走既有 `clipboardWriter`）。
2. `cmd/opstool/paint_inspector_windows.go`：对象详情改为「名称 / 浏览来源 / 限定名 / 库 / schema + 列概览 + 只读预览」，无列时给能力不可用回退。
3. 测试：`ui_v34_sql_detail_windows_test.go`（D3851–D3860）、`ui_v34_sql_preview2_windows_test.go`（D3861–D3865）、`ui_v34_sql_scope2_windows_test.go`（D3866–D3870）。

## 关键约束（重要）
- `paint_*`/`hit`/`chrome`/`layout` 等为 DeepSeek 所有权；`interaction_windows.go`（dispatch 分发）属共享入口，**不可改**。
- 因此预览四入口的**点击分发**尚未接线：命中已注册、动作已装配、逻辑函数可直接测试；但 `dispatch` 需要 Codex 增加一行委派，例如：
  ```go
  // interaction_windows.go · dispatсh 末尾
  default:
      if d.dispatchV34SQL(a) { return }
  ```
  对应实现可放在 `ui_v34_sql_preview_windows.go` 的 `func (d *nativeWindow) dispatchV34SQL(a action) bool`。
- 受影响轮次：D3871–D3875（"真实派发"）将按 PARTIAL 记录并附该补丁。

## 下一轮
- **D3871**（D34-01 第五组：键盘与焦点/真实派发）。其后 D3876–D3900 收尾，再 D34-02…D34-05。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -Package D34-01 -RequireCheckpoint
go test ./cmd/opstool -run 'TestV34' -json -count=1
```

## 避坑（v34 已验证）
- 每组的 JSON 日志必须**独立文件**且**不含注释行**（否则机检解析失败）；五行须引用同一证据 SHA，且**逐组推进**。
- 同一组内五行的 `(Evidence,Test)` 不得重复 → 每个场景一个独立 Test 名。
- 台账观察列不能含英文逗号。
- `newAppState()` 预置多个会话：切会话请用 `d.app.active = len(d.app.sessions)-1`，不要写死索引。
- 对象名可能自带 `schema.table`：`v34ObjectMetaFor` 已按点拆分，避免整串被当标识符。
