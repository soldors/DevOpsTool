# DeepSeek v34 · 完成态

## 状态
- 分支 `v34-deepseek`，基线 `dd161c05`，**250/250 轮完成**。
- 五包 `READY_WITH_GAPS`；整线 `-Agent DeepSeek -RequireComplete` = **RC 0**。
- 计数：**202 PASS / 48 PARTIAL / 0 BLOCKED**。
- 工作树干净（FINAL 提交后）。

## 包结果
| 包 | 轮次 | PASS | PARTIAL | end |
| D34-01 | D3851–D3900 | 40 | 10 | `b0f905ac` |
| D34-02 | D3901–D3950 | 46 | 4 | `b9f29bcb` |
| D34-03 | D3951–D4000 | 45 | 5 | 见 `v34-D34-03-end` |
| D34-04 | D4001–D4050 | 39 | 11 | `963ca032` 之前（见 tag） |
| D34-05 | D4051–D4100 | 32 | 18 | 见 `v34-D34-05-end` |

## 产品改动（4 处，均在所有权内）
1. `ui_v34_sql_preview_windows.go`（新增）：限定名/列概览模型、只读预览语句、详情预览面板、插入与复制。
2. `paint_inspector_windows.go`：对象详情改为「限定名 + 列概览 + 只读预览」。
3. `ui_v34_sql_timeline_windows.go`（新增）：五段状态、冻结目标、失败摘要脱敏、状态条与三个恢复入口。
4. `paint_sql_windows.go`：状态条内嵌结果区顶部。

## 候选（dist/cand，源码 963ca032）
x64 `29EBA706…`；x86 `71FEA305…`；Win7x64 `AC2E97E6…`；Win7x86 `347AC1ED…`（四份 smoke=0）。

## 48 项 PARTIAL（环境/跨线缺项）
- 独占前台：真实拼音、实体键、系统剪贴板、原生另存为、标题栏按键、Narrator。
- 目标机：Win7 x86/x64、Win10、Win11 独立机、异 DPI、负坐标屏、RDP。
- 跨线：D3871–D3875 需 `interaction_windows.go` 的 dispatch 委派（一行，见 D34-01 INTEGRATION）；D4031/D4033 需把详情/导出节点加入 provider 白名单。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -RequireComplete
go test ./cmd/opstool -run 'TestV34' -json -count=1
```

## 台账坑（写进流程，供后续线路复用）
- 轮号正则必须 `^D\d{4},`（`^D39\d{2},` 匹配不到 D4000）。
- 组内五行 `(Evidence,Test)` 不得重复：PASS 用独立 Test 名，PARTIAL 用独立文档。
- 任何补写/改写前面组后，必须按顺序 bump 后续组并逐组 repoint，否则“组证据必须递增”失败。
- 文档里不要出现 `go test` 字样；观察列不能含英文逗号。
- `layout.targetBar` 不要放常驻 UI；状态条按钮用 `hits.add` 而非 `addFocus`。

## 收件链修复记录（重新封存）
- 原始交付保护分支：`v34-deepseek-raw-458f6ace`（= 修复前 `458f6ace`，含越权 a11y 提交，仅留档不合入）。
- 正式收件分支 `v34-deepseek` 重置为原封存点 `a584c11f`，并在此基础上重新封存。
- 移除的越权改动：`cmd/opstool/ui_v6_a11y_windows.go`（不在 v34 DeepSeek ownership）与 `ui_v11_a11y_view_windows.go` 的实验 UIA 节点扩展一并回退到基线；D4031/D4033 因此保持 **PARTIAL**（跨线缺口，待 Codex 在共享入口实现）。
- 同时回退 `layout_windows.go` 的残留空行改动；`paint_sql_windows.go` 仅保留 D34-02 状态条内嵌（7 行增量）。
- 未合入任何 Core/GLM 分支内容；`internal/core`、`interaction_windows.go` 在 `v34-deepseek-baseline..HEAD` 中无改动。
- 标签重封：`v34-D34-04-end` = `963ca032`（D34-04 尾），`v34-D34-05-start` = `963ca032`，`v34-D34-05-end` = 当前 HEAD。
- 五包计数：D34-01 40/10、D34-02 46/4、D34-03 45/5、D34-04 39/11、D34-05 32/18 → **202 PASS / 48 PARTIAL / 0 BLOCKED**。
- 门禁：`go test ./...`（16 包 ok/0 FAIL，偶发 flake 用例单独运行均通过，已在交付说明中记录）、`go vet ./...`=0、`go build ./...` amd64=0/386=0。
- 说明：本线不再包含 `ui_v6_a11y_windows.go` 的 provider 扩展；`TestV34UIAObjectDetailLabel`/`TestV34UIAExportState` 改为锁定"缺口可观察 + 不泄露草稿/路径"，用于防止为通过而扩大 ownership。
