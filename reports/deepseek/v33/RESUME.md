# DeepSeek v33 · RESUME

## 已交付
- 分支 `v33-deepseek` · 基线 `v33-deepseek-baseline` = `41bbc911`（= `v33-D33-01-start`）。
- **D33-01 完成**：`-Package D33-01 -RequireComplete` = `READY_WITH_GAPS 50/50 PASS=42 PARTIAL=8`，end `7eab9dee`（= `v33-D33-02-start`）。
- **D33-02 进行中 30/50**（PASS 27 / PARTIAL 3）：`-Package D33-02 -RequireCheckpoint` 通过。
- 当前 HEAD `b1193713`；工作树干净。

## D33-01 产品改动（所有权内）
1. 新增 `cmd/opstool/ui_v33_shell_focus_windows.go`：按 (hwnd, module, session) 记忆并回访键盘焦点，
   解析顺序 = 显式目标 → 同动作种类 → 会话记忆 → 首个可聚焦项（仅当有目标时兜底）。
2. `cmd/opstool/chrome_windows.go paintFrame` 接入该解析并检测会话/模块切换与重排。
   修前：切标签/切模块后焦点落回首个命中项；修后：回到该会话原操作位置。

## D33-02 已修缺陷
- `live_catalog_windows.go` 的 `catalog-up` 增加读取中拒绝（`s.catalog.id != ""`）：
  修前读取中按“上一层”会把父层出栈导致在途响应落错层（D3654 修前/修后对照）。

## 下一轮
- **D3681**（D33-02 第七组：执行回投）从 `b1193713` 继续。

## 环境缺项（当前累计 9 项 PARTIAL）
D3619/D3620（实体双击/拖动）、D3632（原生另存为归属）、D3641–D3645（Win7 x86/x64、Win10、异 DPI、RDP）、D3662（Enter 打开目录项需 live 回环）、D3679/D3680（真实微软拼音）。

## 复跑命令
```powershell
pwsh -NoProfile -File tasks/long-run-v33/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v33" -Package D33-02 -RequireCheckpoint
go test ./cmd/opstool -run 'TestV33' -json -count=1
```

## 关键做法（避坑）
- 命中表：`tab-close` 等用 `add` 注册（不在焦点链），检查可达性要遍历 `d.hits.regions`；窗控动作是 `caption` + `a`=min/max/close。
- `catalogAction` 的状态推进多经 `loadLiveCatalog`（`d.live` 为空时 no-op），断言应针对 guard/局部状态而非 req 提交。
- 测试夹具避免在 `hwnd != 0` 时调 `activateSession`（会 ensurePane 且 editorLib 为空 panic）；用 `d.app.active` 直接切换。
- `browse.BrowseResult` 用 `Relations/Schemas/Databases` 字段；`core.Paging{Total: ...}` 控制分页行是否出现。
