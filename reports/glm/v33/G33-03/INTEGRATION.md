# G33-03 INTEGRATION · 集成说明

## 交付物
- reports/glm/v33/G33-03/checks/：E1–E10 十组证据（JSON 事件流 + 真机转录 + 截图）。
- PROGRESS.csv：50 行全 PASS。
- 复用 v32 驱动栈（close-matrix / sftp-dialog / terminal-ime）以参数化路径驱动 v33 树。

## 与前包衔接
- start = v33-G33-02-end；G33-04 起 start = 本包 end（v33-G33-03-end）。

## 机检
每五轮 -RequireCheckpoint 退出 0；最终 50/50 全 PASS。
