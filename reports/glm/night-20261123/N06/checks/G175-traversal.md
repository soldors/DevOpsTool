# G175 · API 键盘遍历轨迹与缺口

## 遍历轨迹（1000×720，96 DPI，headless 命中链 + keyboardprobe 双验证）

1. 侧栏：环境下拉 → 集合标题(+新建) → 搜索 → 集合行(含 toggle) → 请求行 → 新建请求
2. 请求行：方法 → URL → 子标签(参数/请求头/请求体) → 请求头键值 → 认证方式
3. 请求行主操作：发送(或取消) → 保存（不可用/窄窗隐藏时整体撤下）
4. 响应：正文/响应头标签 → 详情入口 → 响应体（无焦点内容）

## 键盘通道（Enter 直接派发的动作，interaction_windows.go onKeyDown）

- `api-coll-toggle` / `api-coll` / `api-req` / `api-details`（模态外）
- `api-auth-save` / `api-auth-cancel` / `api-auth-field` / `api-auth-pick`（弹层）
- `restab` / `page` / `theme` / `settings` / `ssh-input`（既有）

## 缺口与处置

| 缺口 | 处置 |
| --- | --- |
| 认证弹层字段值输入依赖IME组合（已验纯逻辑 G197） | 无需修改 |
| 详情面板打开时响应标签行仍在（body 收窄不覆盖） | 单入口语义维持（N02 G117） |
| 子标签(api-reqtab)不在 Enter 白名单 | Tab 到位后需鼠标点击 → 记入 G199 申请 |
