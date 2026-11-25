# D3549 · 本包 50 条 / 工具测试架构 / 资源闭环
- 台账：45 行（本组补至 50）；证据组 10 组。
- 全套复跑：TestV32 126/126 pass；x64/386 build=0；vet=0（见 D3549-summary.log）。
- 工具架构：接收器 x64/x86 各一份（	asks/long-run-v32/drivers/deepseek/uia_receiver.cpp，VS2022 /utf-8 构建）；
  夹具 x64/x86；坐标探针与 GDI 采样为 PowerShell（不注入输入）。
- 资源闭环：D3537–D3540 峰值有界、provider 归零、GDI 回基线；进程外 GetGuiResources 记工具缺项。
<!-- reopen 3546 -->
