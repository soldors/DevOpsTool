# D31-03 · SQL 结果导航、原生导出与历史 · FINAL
轮次 D3201–D3250 · start v31-D31-03-start=46c6f39e。
## 状态 50/50: 43 PASS / 7 PARTIAL / 0 BLOCKED
- 宽表与键盘 D3201-3210: 全 PASS(10k可见/横滚列/页夹紧/末页/筛选/网格Tab/鼠标复制/排序身份/换代失效/紧凑并存)
- 原值与详情 D3211-3220: D3218 PARTIAL(系统剪贴板专用会话); 余 PASS(NULL/长复制/切会话/换代/按钮Enter/CtrlC/失败重试/详情回焦/不触发查询)
- 真实CSV保存 D3221-3230: D3221-24 PARTIAL(原生前台); D3225-D3230 PASS(冻结快照/切模块/关窗/顺序/BOM/取消重试)
- 历史详情 D3231-3240: 全 PASS(四状态/前插/同名/过滤失效/键盘回焦/限长/脱敏/紧凑/重试/独立标签)
- 界面组合 D3241-3250: D3244/D3246 PARTIAL(前台); 余 PASS(闭环/排序导出/回编辑/双架构/旧焦点修复/矩阵)
## 修复: 本包无新增产品缺陷(既有 resultRow 身份/clampFocusIndex/exportCSV 快照已覆盖)。
## 门禁: go test ./cmd/opstool/=ok; go vet=0; x64/386 build=0。
## 实机缺项: 原生另存为四路径/系统剪贴板/DPI切换回焦 需专用前台。
## 参考(db_ops_studio_ui@8970b93): R03 宽表/行身份; R05 结果详情/复制; 导出快照 buildExportSnapshot。
## 下一包 D31-04 start=本包 end。
