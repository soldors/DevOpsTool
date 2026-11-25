# D3397 · 台账型号/证据层级/实拍来源审计
| 轮次段 | 证据类型 | 层级 | 来源 |
| D3351–D3355 | v31 冻结/映射/断言差/修前修后/索引 | SOURCE,INJECT | v31 工作树 + 5e55a30b 临时工作树复现 |
| D3356 | 真实启动居中 | LOCAL | 本机 dist\v32-x64.exe + Win32 查询 |
| D3357–D3360 | 工作区夹紧/负原点/三宽/详情 | INJECT | ui_v32_shell_frame 测试 |
| D3361–D3365 | 真实子窗/恢复/隔离/查找 | INJECT | ui_v32_shell_editor 测试 |
| D3366–D3368 | 各 DPI 命中/控件不相交/最大化 | INJECT | ui_v32_shell_titlebar2 测试 |
| D3369–D3370 | 实体双击/拖动 | LOCAL(PARTIAL) | 缺独占前台，未取证 |
| D3371–D3375 | 字体/回退/测量/省略/缩放 | INJECT | ui_v32_shell_font 测试 |
| D3376–D3380 | 图标像素/缓存/释放/DPI/峰值 | INJECT | ui_v32_shell_icons 测试 + 基线静态对照 |
| D3381–D3385 | 失败命中/分发/焦点环/回焦/状态 | INJECT | ui_v32_shell_failure 测试 |
| D3386–D3390 | 缓冲/裁剪/分栏/探针/截图 | INJECT,LOCAL | repaint 测试 + paintprobe + shots |
| D3391–D3395 | HTML/R09/对比/模拟DPI/目标 | SOURCE,INJECT,SIM_DPI,TARGET(PARTIAL) | 文档 + contrast 测试 |
机型：本机 Win11 build26300 x64，AppliedDPI=144(150%)；无独立 Win7x64/Win10/异DPI双屏。
<!-- group10 evidence -->
