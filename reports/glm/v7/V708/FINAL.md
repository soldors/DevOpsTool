# V708 · G501–G530 最终报告（资产编辑、连接测试和保存恢复）

## 环境

- 分支 `v7-glm`；起 `v7-V708-start`（= V706-end 1c4bb98）→ **终 `v7-V708-end`**；Windows 11 + Demo/隔离 live 配置（openLiveWorkbench + t.TempDir）
- 参考 R08：DevTools `config/profile.go ProfileStore.Upsert`、`settings/profile_identity_test.go`、`test_connection_async_test.go` @ 8970b93（checks/G502-devtools.md）
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**（连接测试终态回投依赖真实窗体消息泵——以直调终态处理器覆盖；E2E 待实机）

## 本包产品改动

- 本包产品代码零改动（`connDialogValidate` 已在 V608 交付）；新增 `ui_v7_modules_assets_conn_windows_test.go`（7 回归）+ checks/G502-devtools.md。

## 回归要点（全 PASS）

- G506：`editLiveConnection` 按资产 ID 加载表单，同名（带序号）资产字段不串
- G508：测试连接提交当前表单快照（connectionInput→testCredentialsKey），编辑字段即取消旧测试（connTypeChar→cancelLiveConnTest），失败后可继续填写
- G511：校验失败（端口 70000）反馈写回表单、草稿与 ID 完整保留；修正后同步持久化重试成功、同 ID upsert 计数=1（无重复）；存储级 IO 回滚由 persistConnection（凭据删除回滚）+ D58 套件出证
- G518：saving/testID 防重入；cancelLiveConnTest 清句柄（真实 service）
- G516/G520/G517/G519：凭据元数据无值、边界输入（空白/长中文/1/65535）、只读默认与生产提示、关闭回收

## 命令与退出码

`go test ./cmd/opstool/ -run TestV708` 0；`go test ./cmd/opstool/` 0；`go vet` 0；`-paintprobe`/`-keyboardprobe`/`-smoke` PASS。

## 截图

shots/assets-{light,dark,compact,dpi125}.png + batch.ps1。

## 待验

| 项 | 类型 |
| --- | --- |
| 连接测试终态回投 E2E（真实窗体消息泵） | 合并后实机 |
| 真实 PostgreSQL 测试连接（只读会话确认） | 授权环境 |
| 弹窗中文 IME 实输 | 目标设备 |
