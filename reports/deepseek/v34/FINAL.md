# OpsTool v34 · DeepSeek 整线 FINAL
- 分支 `v34-deepseek`，基线 `v34-deepseek-baseline` = `dd161c05`。
- 250 轮：D34-01..D34-05 各 50 轮。
## 计数
| 包 | PASS | PARTIAL | BLOCKED |
| D34-01 对象详情/列元数据/只读预览 | 40 | 10 | 0 |
| D34-02 SQL 状态时间线与失败恢复 | 46 | 4 | 0 |
| D34-03 结果概览/列详情/导出确认 | 45 | 5 | 0 |
| D34-04 首启/缩放/可达性 | 39 | 11 | 0 |
| D34-05 SQL 候选与人工验收包 | 32 | 18 | 0 |
| 合计 | 202 | 48 | 0 |
## 产品改动（所有权内）
1. 新增 `cmd/opstool/ui_v34_sql_preview_windows.go`：对象限定名与列概览模型、只读预览语句生成、详情预览面板（查看/复制/插入当前标签/插入新标签）、插入与复制实现。
2. `cmd/opstool/paint_inspector_windows.go`：对象详情改为「名称/浏览来源/限定名/库/schema + 列概览 + 只读预览」。
3. 新增 `cmd/opstool/ui_v34_sql_timeline_windows.go`：五段执行状态（排队/连接/执行/返回/终态）、冻结目标、失败摘要与脱敏、状态条与三个恢复入口（复用 run/restab/inspector）。
4. `cmd/opstool/paint_sql_windows.go`：状态条内嵌结果区顶部（内部下移，不改全局布局）。
## 候选（本地 dist/cand，源码 963ca032）
| 候选 | 架构 | SHA256 |
| v34-win-x64 | x86-64 | 29EBA7068716B81564C92D3BE85E0C10BA8C85F0DD4D77977657E179E38AB3F3 |
| v34-win-x86 | i386 | 71FEA3052E8946BB078E9286A394906435537B70A5C47978B4DD426F6ADCBE8C |
| OpsTool-Win7-x64 | x86-64 | AC2E97E60D857892423A7A08DE511F1D1B7FF86B96BDBCA08819648260C035F5 |
| OpsTool-Win7-x86 | i386 | 347AC1EDCF494E4770230A9CA9C53BB66B81E37B81FF6DC4D4B7900A79F40069 |
## 门禁与探针
smoke=0（四候选）；paintprobe RESULT=PASS（GDI 104→103）；keyboardprobe 六模块 OK；验收脚本分码 0/3/4/5/6 实测。
## 48 项 PARTIAL（环境缺项）
- 独占前台：真实拼音、实体键、系统剪贴板、原生另存为、标题栏实体按键、Narrator、真实点击派发（D3871–D3875 需 Codex 加 dispatch 委派）。
- 目标机：Win7 x86/x64、Win10、Win11 独立机、异 DPI、负坐标屏、RDP。
- 实验 UIA：详情/导出节点未进 provider 白名单（D4031/D4033）。
## 交接
代码/证据/候选留本地；建议 Codex 合并 4 个产品文件 + 新增 `ui_v34_*` 测试与驱动，再按各包 FINAL 的缺项清单回收 PARTIAL。
