# D34-04 · FINAL
轮次 D4001–D4050 · start = `v34-D34-04-start`。
## 状态（50/50：39 PASS / 11 PARTIAL / 0 BLOCKED）
- 启动几何 D4001–D4005：全 PASS（居中/小屏/负坐标/最大化还原/旧位置失效）。
- 窗口动作 D4006–D4010：D4006–D4008 PASS；D4009/D4010 PARTIAL（实体还原/跨屏）。
- 尺寸与重绘 D4011–D4015：D4011–D4014 PASS（常规/紧凑/125%/150%）；D4015 PARTIAL（真实异 DPI）。
- 字体图标 D4016–D4020：全 PASS。
- 模态可操作 D4021–D4025：D4021/D4022/D4023/D4025 PASS；D4024 PARTIAL（原生对话框）。
- 关键键盘 D4026–D4030：D4026–D4029 PASS；D4030 PARTIAL（实体回焦）。
- 实验 UIA D4031–D4035：D4032/D4034/D4035 PASS；**D4031/D4033 PARTIAL**（详情/导出节点未进 provider 白名单，属实验 UIA 扩展项）。
- 资源与会话 D4036–D4040：全 PASS（多编辑器 HWND/重绘/深色缓存/分栏/空闲点击）。
- 平台差异 D4041–D4045：D4045 PASS；D4041–D4044 PARTIAL（Win7/Win10/RDP/Narrator）。
- 包交接 D4046–D4050：全 PASS（三探针实测）。
## 产品改动
无（本包以验证与可达性为主；新增 `ui_v34_shell_*_windows_test.go` 三个测试文件）。
## 探针（dist/v34-win-x64.exe）
smoke=0；paintprobe RESULT=PASS；keyboardprobe 六模块 OK（详见 checks/D4046-4050-probes.log）。
## 未验（11 项 PARTIAL）
实体还原/跨屏、真实异 DPI、原生对话框、实体键盘回焦、UIA 详情与导出节点、Win7/Win10/RDP/Narrator。
## 交接
下一包 D34-05（D4051–D4100，候选与人工验收包）start = 本包 end。
