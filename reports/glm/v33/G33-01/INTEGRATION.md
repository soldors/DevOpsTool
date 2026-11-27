# G33-01 INTEGRATION · 集成说明

## 交付物
- tasks/long-run-v33/drivers/glm/v33-local-clipboard-assets-theme.ps1：v33 本地驱动
  （剪贴板读回/资产表单/主题截图，补 SendMessageW 声明）。
- reports/glm/v33/G33-01/checks/：E1–E10 十组证据（JSON 事件流 + 真机转录 + 截图）。
- reports/glm/v33/G33-01/PROGRESS.csv：50 行全 PASS。

## 与前置衔接
- 基线 = v32 修复线末包 end（2af83220）；回归底座 = v32 修复线 85 用例 + v32 全部验证过的驱动栈。
- G33-02 起 start = 本包 end（v33-G33-01-end）。

## 机检
每五轮 -RequireCheckpoint 退出 0；最终 50/50 全 PASS。
