# V1311 · 10k 宽表、CSV 原生保存与文件一致性 · FINAL（D1961–D2010）
## 摘要
- 起始 `v13-V1311-start`=V1309-end。结论：50 轮，PASS 43 / PARTIAL 7 / BLOCKED 0。
- 环境 Win11 build26300；嵌入式 PG16 回环可用。
## 真库/CSV 证据
- `TestLiveLoopback` **7/7 PASS**（`checks/D1965-loopback.txt`）；CSV/export 定向 **19 PASS**（`checks/D2005-csv-tests.log`）。
- 10k 宽表截图 `shots/D1966-wide-10k.png`。
## 十组 SHA
`72d566b 780284c 47c010d 5bbdcba 39ba8be f838bb5 2f0c0eb 5d899a5 19e5d72 8f3e0b8`
## 待验（PARTIAL 7 项）
- 前台详情复制/系统剪贴板读回（D1971/1972）、前台另存为对话框/Esc（D1976/1977）、文件对话框焦点回焦（D2001）、真实缩放导出/停止（D2002）、前台录制（D2004）：交互桌面手动验收；逻辑/回环/CSV 字节已覆盖。
