# V702 · G411–G440 最终报告（API 草稿归属与请求编辑）

## 环境

- 分支 `v7-glm`；基线 `v7-ui-baseline`（b6aea55，含 3af517a ✓）；起 `v7-V702-start` → **终 `v7-V702-end`**
- 参考 R02：DevTools `db_ops_studio_ui @ 8970b93`（tab_identity_test.go / view.go switchTab、buildSpec、sendCurrent / favorites.go / request_builder.go）
- 30 轮：**29 PASS + 1 PARTIAL（G423 鼠标定位光标=共享输入路由）+ 0 BLOCKED**

## 用户可见差异

1. **切换请求不再隐式改写已保存请求**：编辑按请求 ID 保存在内存工作稿（含编辑位），切换自动保存/恢复工作稿；「保存」按钮显式落盘并清除工作稿；保存失败（校验/存储错误）工作稿保留可重试。
2. 未挂靠草稿（无选中请求的编辑）只继承一次，重复新建相互独立（修复继承后 stash 重建孤儿的问题）。
3. 删除请求后遗留工作稿自动清理；重开只呈现显式保存的内容。

## R02 出处与差异（详见 checks/G412-devtools.md）

- 采纳：ID 唯一键归属工作稿（tab_identity）、发送前快照顺序（buildSpec/sendCurrent，OpsTool 已有 sendID/viewID 归属保持）、显式保存模型。
- 未采纳：按 Name 的收藏 upsert（与集合/ID 冲突）；BuildRequest 的 map 去重参数（OpsTool 保序保重复键）。
- 差异：DevTools 工作稿即页签控件态；OpsTool 用 `draftsByID` 数据态实现同语义（GDI 无每页控件）。

## 命令与退出码（实测）

| 命令 | 退出码 |
| --- | --- |
| `go test ./cmd/opstool/ -run TestV702 -v`（11 项） | 0 |
| `go test ./cmd/opstool/`（含更新的 V602 语义断言） | 0 |
| `go test ./...` / `go vet ./...` | 0 / 0 |
| `-paintprobe` / `-keyboardprobe` / `-smoke` | PASS ×3 |
| D60/D31/D32/D62 回环套件 | 0 |

## 截图

shots/api-{light,dark,compact,dpi125}.png（模拟 125%）；batch.ps1 可复跑。

## 待验

| 项 | 类型 |
| --- | --- |
| G423 鼠标定位光标 | Codex（共享输入路由；End-caret/退格已实现） |
| live 存储真实失败注入 | 本机用 chmod 只读模拟；真实盘故障待授权环境 |
| 实机深色 125%/150% | 目标设备 |
