# G190 · 追踪/审计实测键鼠路径与共用动作需求

## 键鼠路径（800×600 紧凑 + 1000×720 常规）

- 追踪：Tab 链 = 搜索 → 耗时门槛 → 记录行（G186 修复后可焦点）→ 行 Enter/点击打开 inspector 详情 → inspector 内返回
- 审计：Tab 链 = 搜索 → 模块筛选 →（行不可焦点，见下）
- 鼠标：行点击选择/详情；空态恢复（G128）；长列表封顶可视行（G163）

## 共用动作需求（承接给 Codex/DeepSeek）

1. `paint_grid_windows.go:491` 审计历史行 `d.hits.add` → 建议改 `addFocus`（行键盘选择/Enter 打开详情）。该文件归共享维护方；GLM 侧 trace-row 已在 N06 修复为 addFocus。
2. 空结果焦点返回（G187）依赖上项：行撤下后 Tab 自然回落搜索/筛选，无需额外动作。
3. `trace-row`/`histrow` 语义建议统一：Enter = 打开详情（trace 已有 inspector 通道）。
