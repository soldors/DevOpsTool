# D31-05 · INTEGRATION

## 交付物对接
- 四候选（x64/x86/Win7x64/Win7x86）对应同一源码 SHA `bf5bc496`；本轮 SQL/窗口/无障碍证据均可在同产物上复跑：
  - SQL 链路：D3331（首屏→查询→复制→CSV 读回）
  - 窗口/首帧：D31-01 D3101–D3150
  - 无障碍：D31-04 D3253–D3300
- 离线校验脚本与目标机手册构成最小交接集（`verify_candidate.ps1` + D3311–D3319）。

## 与主线的接口
- 未改公共窗口过程/输入分发/全局状态（Codex）；未改 Core（result/export/sqltext）与 GLM 模块。
- 产品改动仅 2 处（font 空栈守卫、chrome 查找焦点保留），均在 DeepSeek ownership 内。

## 合并建议（给 Codex）
1. 审核并合入 2 个产品文件 + 新增 `cmd/opstool/ui_v31_*` 测试；
2. `reports/deepseek/v31/**` 全量保留作证据；
3. 候选二进制留在本地 `dist/`，按 D3349 哈希对账，不进入 Git；
4. 实机缺口按 D3347 清单在目标环境复跑后回填状态，不改本线结论。

## 风险与备注
- 49 项 PARTIAL 全部为环境缺项（目标机/前台/异DPI/RDP/IME/读屏），无产品行为缺陷未修。
- Win7 SP1 x86 沿用用户首轮通过记录，但本线新 SHA 需实机复跑后才可宣称通过。
