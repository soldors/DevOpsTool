# G3355 · 旧轮次 → 新轮次对照表

| 旧轮次 | 旧证据/测试 | 新轮次 | 实际层级 | 证据路径（本轮） | 待补事项 |
| --- | --- | --- | --- | --- | --- |
| G3104/G3121 | TestNV31G1RealTerminalToAudit | G3354 | LOOPBACK | checks/G3354-v31-tests-rerun.json.log | 无（负例已确定性化） |
| G3134–G3138 | TestNV31G3AuditOversizeAndIOFail | G3354 | LOOPBACK | 同上 | 无（超限/IO 失败/去重内建负例） |
| G31-0205 | TestNV31G2TwoRequestDiskDigest | G3354 | LOOPBACK | 同上 | 无（落盘+冷重开回读） |
| G3123/G31-0204 | TestNV31G7CompactKeyboardDispatch | G3356 起 | LOCAL | 待复跑（前台驱动） | 需独占前台窗口 |
| G31-0202/G31-0203 | TestNV31G2Serve/TestNight31G2Serve 夹具 | G3356 起 | LOOPBACK | 待复跑 | 真前台驱动脚本 |
| G3149 | TestNV31G9SelectorSessionChanged | G3356 起 | LOOPBACK | 待复跑 | 无 |
| G31-0101..G3150 其余 | G3101-full-suite.log | G3356..G3400 | 按项 | 重建台账逐轮补 | 45 行模板复用行需逐行实证 |
| G31-0201..G31-0505 | G31-0X-full-suite.log | G3401..G3600 | 按项 | 各包重建台账 | 每包另 45 轮待实证 |

待补事项汇总：①LOCAL/TARGET 层（前台驱动、目标机）在缺机时标 PARTIAL 并写复跑条件；
②旧 48/45 行文本日志不可机检，一律以本轮 JSON 事件流重出证据；③候选哈希与冒烟在
G32-05 收口时按实际产物记录。
