# D34-02 · FINAL
轮次 D3901–D3950 · start `v34-D34-02-start` = `b0f905ac`。
## 状态（50/50：41 PASS / 9 PARTIAL / 0 BLOCKED）
- 时间线显示（D3901–D3905）：全 PASS（排队/连接/执行/返回/终态五段）。
- 目标和归属（D3906–D3910）：全 PASS（生产只读/测试只读/浏览独立/按标签/旧结果晚到）。
- 错误内容（D3911–D3915）：全 PASS（连接/认证/权限/语法/超时五类，host:port 与 password 脱敏）。
- 恢复路径（D3916–D3920）：全 PASS（再次执行/历史标签/失败详情/取消后可编辑/选区保留）。
- 一致性（D3921–D3925）：全 PASS（取消与成功竞争、切标签、切模块、关后台标签、快速重跑）。
- 紧凑信息（D3926–D3930）：全 PASS（760/1000/长连接名/深色/192DPI）。
- 焦点恢复（D3931–D3935）：全 PASS（结果信息/关闭详情/Tab/模态/Ctrl+Enter）。
- 中文输入（D3936–D3940）：D3936/D3937 PASS；D3938–D3940 PARTIAL（前台实体与异 DPI）。
- 性能与可达（D3941–D3945）：D3941–D3944 PASS；D3945 PARTIAL（读屏）。
- 包交接（D3946–D3950）：全 PASS。
## 产品改动
1. 新增 `cmd/opstool/ui_v34_sql_timeline_windows.go`：五段阶段推导、冻结目标、失败摘要与脱敏、状态条与三个恢复入口（复用 `run`/`restab`/`inspector`）。
2. `cmd/opstool/paint_sql_windows.go`：状态条内嵌结果区顶部（内部下移，不改全局布局）。
## 证据
`checks/` 十组 JSON 日志与 D3938–D3940/D3945 的 PARTIAL 说明；`shots/status-strip-failed.png`。
## 未验与跨线
- D3938/D3939（前台实体拼音与 F5）、D3940（异 DPI）、D3945（读屏）记 PARTIAL 并附步骤。
- Core C34-02 审定后：把阶段/诊断字段接入 `v34Stages` 与 `v34ErrorSummary` 的数据来源，UI 无需改。
## 交接
下一包 D34-03（D3951–D4000，结果概览/列详情/导出确认）start = 本包 end。
