# G34-01 · FINAL
轮次 G3851–G3900 · start `v34-G34-01-start` = `v34-glm-baseline`。
## 状态（50/50：45 PASS / 5 PARTIAL / 0 BLOCKED）
- 集合检索 G3851–G3855：全 PASS
- 搜索状态 G3856–G3860：全 PASS
- 创建副本 G3861–G3865：全 PASS
- 敏感字段 G3866–G3870：全 PASS
- 保存恢复 G3871–G3875：全 PASS
- 编辑与路径 G3876–G3880：全 PASS
- 实际前台 G3881–G3885：**全 PARTIAL（LOCAL 缺独占桌面）**
- 回环验证 G3886–G3890：全 PASS（复用 D30–D33 httptest 回环套件）
- 布局兼容 G3891–G3895：全 PASS
- 包交接 G3896–G3900：全 PASS
## 产品改动（GLM 所有权内）
- 新增 `cmd/opstool/ui_v34_modules_api_flow.go`：集合检索/选择收敛/按稳定 ID 复制请求/脱敏摘要/磁盘↔UI 规格映射。
- 新增测试 `ui_v34_modules_api_flow_test.go`、`ui_v34_modules_api_save_windows_test.go`。
## 证据
`checks/` 十组 `go test -json` 日志 + G3881–G3885 LOCAL 缺项说明 + 交接文档。
## 未验（5 项 PARTIAL）
G3881–G3885 需独占可操作桌面（真实输入/鼠标定位/焦点切换/IME 取消）。
