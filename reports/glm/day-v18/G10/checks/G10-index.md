# 非 SQL 用户路径验收索引（GLM · day-v18 · 候选 x64）

候选 SHA256：见 candidate-sha256.txt（opstool-v18-glm-x64.exe，本线源码构建）。

## API（模块 api）
1. 启动：`opstool.exe -live -data-dir <dir> -module api`
2. 编辑：点击 URL 条 → 键入 URL → 发送（回环实收）——回环 ✓ / 真实桌面待验（需独占前台）
3. 认证：认证按钮 → 绑定凭据引用 → 保存 → 送达 Authorization 头——回环 ✓ / 前台待验
4. 保存/重开：保存请求 → 关窗 → 重开校验 api.json——DISK ✓

## SSH/SFTP（模块 ssh）
1. 主机清单来自 <dir>/ssh_hosts.json；预确认信任 ssh_trust.json——回环 ✓
2. 点击主机 → 连接 → 已连接（真实握手）——回环 ✓ / 真实桌面 ✓（day-v18 G1 实测）
3. 打开文件 → 下载 → 原生另存为对话框 → 取消/覆盖——回环+注入 ✓ / 原生对话框前台待验（G1 补测）
4. 零字节/中文文件名——回环 ✓（G8）

## 资产（模块 assets）
1. 生产约束：envProd → verify-full + 只读——STATE ✓
2. 回环真库连接测试（TLS 错误类别/只读会话 74ms）——回环真库 ✓（G4）
3. 只读 SELECT / 写拒绝——回环真库 ✓（G4）

## 审计（模块 audit）
1. 回环操作 → history.jsonl 记录（http-request / sftp-download / ssh-session）——回环 ✓（G5）
2. 重开 → 检索 → 详情 → 复制摘要 → 独立进程读回系统剪贴板——真实桌面 ✓（G5 实测）
3. 脱敏：摘要无秘密字段——注入 ✓（G5）

## 关窗回收
WM_CLOSE（= 顶栏 X / Alt+F4）→ 退出码 0 + 会话归零 + 重开——真实桌面 ✓（G3）；挂起传输关窗——注入 ✓（G3）
