# G34-02 · FINAL
轮次 G3901–G3950 · start `v34-G34-02-start`。
## 状态（50/50：47 PASS / 3 PARTIAL / 0 BLOCKED）
- 响应会话 G3901–G3905：全 PASS（比较范围与不可比条件）
- 摘要比较 G3906–G3910：全 PASS（状态/耗时/大小/头/截断）
- 保留边界 G3911–G3915：全 PASS（特大响应摘要、释放、清空、关标签、模块切换）
- 失败状态 G3916–G3920：全 PASS（回环超时/截断/迟到 ID 等真实套件）
- 在飞归属 G3921–G3925：全 PASS（慢响应、取消后发送、并发关停）
- 出站边界 G3926–G3930：全 PASS（无凭据零出站、状态机、重开配置）
- 敏感数据 G3931–G3935：G3931–G3934 PASS；**G3935 PARTIAL（LOCAL 剪贴板）**
- UI 用户路径 G3936–G3940：G3936–G3938 PASS；**G3939/G3940 PARTIAL（LOCAL 实体输入/焦点）**
- 性能和资源 G3941–G3945：全 PASS（并发关停、超时、截断、关停审计）
- 包交接 G3946–G3950：全 PASS
## 产品改动（GLM ownership 内）
- 新增 `cmd/opstool/ui_v34_modules_api_compare.go`：响应最小摘要、可比性判定、差异维度与单行渲染、会话清空/释放、最新发送胜出。
- 新增测试 `ui_v34_modules_api_compare_test.go`（G3901–G3915）。
## 证据
`checks/` 十组日志 + G3935/G3939/G3940 LOCAL 说明。
