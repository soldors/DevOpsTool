# D2 · 修复 UIA 虚拟子树参考夹具 · RESULT

Status: PASS

Evidence: SOURCE|checks/D2-fixture-x64.log
Evidence: SOURCE|checks/D2-fixture-x86.log

## 结论

- 从 day-v21 D1 夹具取可复用部分，交付**修复后的参考夹具** `tasks/day-v22/drivers/deepseek/uia_fixture.cpp`（x64/x86），按联审要求修正：
  - **实际变更已查询状态再发事件**：Name `nav-0→nav-1`、IsEnabled `1→0`、子节点存在 `present→absent→present` 均先改 provider 状态，`tree[...]` 逐阶段打印改前/改后树枚举（root_children/child_present/child_name/child_enabled），再 Raise。
  - **ChildAdded 从子 provider 发出**（`UiaRaiseStructureChangedEvent(child, ChildAdded, null, 0)`），**ChildRemoved 从根携带被移除节点 RuntimeID**（`UiaRaiseStructureChangedEvent(root, ChildRemoved, [3,42], 2)`）——符合 SDK 语义。
  - **就绪信号替代固定时钟**：ready 后固定 3s 就绪窗口供接收器订阅，再按序触发（不再按启动固定计时）。
- **原生 x64/x86 提供方均运行**：两架构 `raise Name/IsEnabled/ChildRemoved/ChildAdded hr=0x0`，`STEPS_DONE`、`EXIT`。配合 D1 原生接收器：**结构回调真实收到 ×2（NONZERO=1）**，证明修复后对照链路成立（day-v21 修复前客户端接收 0）。
- **零回调因素已排除/记录**：旧版 PowerShell STA 是主要阻塞（改原生 MTA 接收器后结构可达）；PropertyChanged 属性回调仍 0（客户端缓存/路由差异，本次两架构一致，留最小复现）；`go_signal` 事件握手在本地命名下不稳定，已用固定就绪窗口替代并如实记录。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64（构建机）；提供方 x64/x86 编译（VS2022 MSVC）；桌面共用、无独占前台。

## 已验（SOURCE，`checks/D2-fixture-{x64,x86}.log`）

- 初始 `tree[initial] root_children=1 child_present=1 child_name=nav-0 child_enabled=1`；
- `after_name_change child_name=nav-1`→`raise Name hr=0x0 old="nav-0" new="nav-1"`；
- `after_enabled_change child_enabled=0`→`raise IsEnabled hr=0x0 old=TRUE new=FALSE`；
- `after_child_remove root_children=0`→`raise ChildRemoved(from root) hr=0x0 rt=[3,42]`；
- `after_child_add root_children=1`→`raise ChildAdded(from child) hr=0x0 rt=null len=0`；`STEPS_DONE`/`EXIT`。
- 接收侧（D1）：结构回调 ×2 `NONZERO_PROP_OR_STRUCT=1`，两架构 exit 0。

## 修复前 vs 修复后

- 修复前（day-v21）：事件从根上报并传子 RuntimeID、未同步更新 Name/IsEnabled/结构、按固定计时触发；PowerShell STA 客户端接收 0。
- 修复后（本项）：真实变更 + 正确来源/RuntimeID + 就绪窗口；原生 MTA 接收器**真实收到结构回调**（至少一个稳定结构事件阳性）。

## 缺什么 / 补测 / 最小失败复现

- PropertyChanged 属性回调未达：最小复现——`uia_fixture-x64.exe` + `uia_receiver-x64.exe OpsToolDay22UiaFixture`，属性计数 0、结构计数 2（日志即复现）。已给接收器缓存 `AddProperty(Name/IsEnabled)` 仍 0，需进一步定位属性投递条件（UIA 对自定义 fragment 属性事件的路由）。
- Focus 真实迁移需独占前台。

## 构建/复跑

```
cl /nologo /EHsc /std:c++17 /DUNICODE /D_UNICODE uia_fixture.cpp /Fe:uia_fixture-x64.exe /link user32.lib ole32.lib oleaut32.lib uiautomationcore.lib
uia_fixture-x64.exe   (起夹具，ready 后等 3s 就绪窗口)
uia_receiver-x64.exe OpsToolDay22UiaFixture   (结构回调 NONZERO=1)
```

## 源码改动（本线所有权 `tasks/day-v22/drivers/deepseek/*.cpp`）

- 新增 `uia_fixture.cpp`。无 `cmd/opstool` 产品源码改动。
