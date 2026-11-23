# V1407 · SQL 宽表键盘选择与系统剪贴板 · FINAL（D2261–D2310）
## 摘要
- 起始 `v14-V1407-start`=V1405-end。结论：50 轮，PASS 42 / PARTIAL 8 / BLOCKED 0。
- 环境 Win11 build26300；嵌入式 PG16 回环可用。
## 结论
- 键盘选择/绝对行身份/排序筛选定位/详情复制/跨标签复制以 INJECT（18 定向测试 + loopback）验证；宽表对齐/深色对比 LOCAL；`checks/D2265-loopback.txt`、`D2306-copy-tests.log`、`shots/D2296-wide.png`。
- 系统剪贴板实际 CF_UNICODETEXT 读回/前台独占会话/真实目标机（D2281-2285/2286/2290/2304）— PARTIAL。
## 十组 SHA
`774ed91 bf6ece5 00063d7 6f0ab09 c430184 918c505 0d378ca 66693d9 38feddb 7908553`
## 待验（PARTIAL 8 项）
- 系统剪贴板读回、前台独占会话、真实目标机键盘复制；逻辑/loopback/宽表已覆盖。
