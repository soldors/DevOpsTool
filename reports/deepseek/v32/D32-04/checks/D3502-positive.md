# D3502 · 可控 Win32 参考窗口：结构事件非零与 RuntimeID
- 参考窗口：`tasks/long-run-v32/drivers/deepseek/uia_fixture.cpp`（类 `OpsToolDay22UiaFixture`，虚拟子树 2 节点）。
- 实测（x64）：`PRE_ENUM` 输出 4 条完整 RuntimeID；`PROP#1 Name new="nav-1"`、`PROP#2 IsEnabled new=0`；
  `STRUCT#1..3 type=1 rt=[42,854370,4,42]` 与 `rt=[42,854370]`；`COUNTS prop=2 struct=3 focus=0`；`NONZERO_PROP_OR_STRUCT=1`；`EXIT`；退出码 0。
- 结论：结构事件非零并携带 RuntimeID，阳性对照成立。
