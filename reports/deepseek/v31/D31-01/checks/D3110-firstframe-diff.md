# D3110 正常/紧凑首帧差异清单 (SOURCE)
normal 1400x900: topbar full height, sidebar default width, editor+results 分栏常规.
compact 1000x720(compact<1024): 紧凑侧栏宽(sidebarCompact), 编辑/结果区压缩但主操作(编辑/结果/分栏)非空可达.
min 760x560: 编辑/结果仍正, 分栏夹在两者间.
差异: 侧栏宽(D3103/D3104 已验证 compact 判定与可达性); 顶栏高度不变; 结果区分页仍绘.
结论: 正常/紧凑仅侧栏与内容区压缩, 顶栏/状态栏/分栏结构一致, 无结构差异.
