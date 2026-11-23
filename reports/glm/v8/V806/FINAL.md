# V806 · G621–G650 最终报告（审计与追踪记录检索和详情可达）

## 环境
- 分支 `v8-glm`；起 `v8-V806-start`（= V804-end）→ **终 `v8-V806-end`**；Windows 11 + Demo/合成 500 条
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**（audit-copy-summary dispatch 待 Codex）

## 本包产品改动（GLM 所有权内）
| 文件 | 改动 |
| --- | --- |
| `ui_v8_modules_audit_windows.go`（新增） | `auditCopySummary`（复制脱敏摘要，注入式剪贴板）+ `paintAuditCopyButton`（复制摘要按钮登记） |
| `ui_followup_audit_windows.go` | 详情头部接入复制摘要按钮 |
| `ui_v8_modules_trace_audit_windows_test.go`（新增） | 8 回归（预览/复制/键盘翻页/中文裁切/末页焦点/表单顺序/重入过期/数量版本） |

## 回归要点
- G631/G489：长摘要限长预览（auditDetailPreview，R06 语义）
- G632：复制摘要文本含时间/模块/操作/目标/摘要；未打开详情拒绝；无秘密
- G626/G637：键盘焦点链含搜索/门槛/下一页（第 2 页含上一页）
- G627：rune 安全中文/长目标搜索
- G628/G635：筛除末页关闭详情 → 回搜索
- G653/G654/G659/G660/G665：按 ID 编辑、live 表单字段顺序、测试重入/编辑过期、新增/编辑数量与版本（store 拒重名 = G515 口径）

## 命令与退出码
`go test ./cmd/opstool/` 0；`go vet` 0；探针 ×2 + smoke PASS；全量 16 包。

## 待验
- `audit-copy-summary` dispatch（Codex）；真实窗体复制 E2E。
