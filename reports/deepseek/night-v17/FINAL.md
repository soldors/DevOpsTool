# night-v17 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `night-v17-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\night-v17\deepseek-ui`。
- 源码起 SHA：`night-v17-follow-up-base` = `9af2a421b57f63d72f4ecc14440f59cd2c2e12d6`。
- 源码止 SHA（HEAD）：`86358a94e39a527a46b22755e9836fe03eb9df67`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64，host DPI≈150%；Go go1.26.1；嵌入式 PostgreSQL 16 回环；**无独立 Win7/Win10 目标机、无独占授权前台、无读屏器、无目标字体环境**。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 证据（`reports/deepseek/night-v17/<ID>/`） |
| --- | --- | --- | --- | --- |
| D1 | 对象树权限失败与原地重试 | PARTIAL | `85cb088` | checks/D1-catalog-retry-tests.log、D1-loopback-catalog.log |
| D2 | SQL 消息面板的错误恢复 | PARTIAL | `795fe90` | checks/D2-msg-recovery-tests.log、D2-loopback-error.log |
| D3 | 列字段详情与对象归属 | PARTIAL | `7ba3856` | checks/D3-column-detail-tests.log |
| D4 | 横向滚动后的表头和网格命中 | **PASS** | `4074888` | checks/D4-hscroll-hit-test.log |
| D5 | Win7 x86 冷启动真实取证 | PARTIAL | `b55ba98` | LOCAL/D5-current-smoke.txt、BUILD/D5-candidates-sha.txt |
| D6 | 多编辑器生命周期资源压力 | PARTIAL | `06f7662` | LOCAL/D6-paintprobe-x3.log、D6-stress-run.log、INJECT/D6-multieditor-stress.ps1 |
| D7 | 独立数据目录 Demo/真实模式隔离 | PARTIAL | `3ce193e` | LOCAL/D7-isolation.log |
| D8 | SQL 只读下的复合语句边界 | **PASS** | `4d0e114` | INJECT/D8-boundary-tests.log、LOOPBACK/D8-loopback-readonly.log |
| D9 | 跨模块返回 SQL 的焦点与编辑连续性 | PARTIAL | `0e75fd0` | INJECT/D9-module-return-tests.log |
| D10 | 实际 CJK 回退与图标对齐 | PARTIAL | `86358a9` | LOCAL/D10-96dpi.png、SIM_DPI/D10-120dpi.png、INJECT/D10-font-geometry-tests.log |

## 实际缺陷与源码修复

- **本轮未发现需修复的产品缺陷**（各路径按现有入口符合任务验收：状态区分/重试、终态恢复、列归属守卫、右端列头命中、复合语句边界、模块返回连续性均正确）。仅新增本线 owned 测试与可复跑探针，**无产品源码改动、无共享入口需交 Codex**。

## 首次实测证据（真实层）

- **D4 PASS**：内存 DC（CreateCompatibleDC+兼容位图）在紧凑窗绘制 20 列宽表，推到右端后高序号列(c10+)标题登记 sort 命中、鼠标中心命中该列 sort 动作、按该列排序顺序一致（真实绘制+命中）。
- **D8 PASS**：注释/`'a;b'`/`$$x;y$$` 边界切分=3、单条选区可执行、跨条选区拒绝、光标定位（INJECT）+ 只读 SELECT/写拒绝（LOOPBACK）。
- D1/D2/D3/D9：状态机/终态恢复/列归属/迟到丢弃/模块返回连续性 INJECT；D1/D2/D8 附真库回环。
- D6：paintprobe ×3 GDI 104→103 无泄漏、真实进程句柄恒定 222（LOCAL）。
- D7：Demo 不读写 data-dir（干扰文件不误读）、live 拒绝模拟自检（LOCAL）。
- D5/D10：候选构建+SHA、当前机 LOCAL 冒烟/截图 + 模拟 120 DPI（真实目标机/字体 PARTIAL）。

## 共享入口建议（Codex）

- 本轮**无需共享 diff**。D5 目标机取证、D7 live 交互隔离、D10 目标字体/真实 DPI 均属环境缺项，非代码接线；可用本线交付的 `D6-multieditor-stress.ps1` 等探针在有前台/目标机时复跑。

## 待实机项（决定 PARTIAL）

- **独立 Win7 SP1 x86 目标机**（D5 冷启动/Scintilla/字体/再启真实取证）。
- **独占授权前台**：D1 权限失败重试、D2 消息页签重跑、D3 快速切表、D6 多会话实例/句柄、D9 键盘/鼠标跨模块返回 实拍。
- **交互式真实 DB live 会话**（D7 保存连接列表跨目录/跨进程隔离）。
- **目标桌面 + 指定字体 + 两个真实系统 DPI**（D10 真实字体回退与物理像素测量；模拟 DPI 已单列）。

## 复跑命令（退出码，均 0）

```
go build ./... ; go vet ./...
go test ./cmd/opstool/ -run 'TestD1CatalogStatesDistinct|TestD1BrowseFailureKeepsExecTargetAndLayer' -v
go test ./cmd/opstool/ -run 'TestD2TerminalStates|TestD2RerunAfterCancel|TestD2ErrorMessageNoSecret' -v
go test ./cmd/opstool/ -run 'TestD3ColumnDetailFields|TestD3LateColumnResponseDropped|TestD3CollapseDropsLate' -v
go test ./cmd/opstool/ -run 'TestD4HScrollHeaderHit' -v
go test ./cmd/opstool/ -run 'TestD6...'  # paintprobe/probe 见 D6
go test ./cmd/opstool/ -run 'TestD8StatementBoundaries|TestD8SelectionSingleVsMulti|TestD8LocateByCursor' -v
go test ./cmd/opstool/ -run 'TestD9ModuleRoundTripKeepsEditor|TestD9LeaveClearsTransientFocus|TestD9ReturnActivateKeepsPerSessionDraft' -v
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackCatalogPaging|TestLiveLoopbackReadOnlySelect|TestLiveLoopbackWriteDenied' -v
```

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue night-v17 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据留本地分支 `night-v17-deepseek`（HEAD `86358a9`），未推送/未发布。由 Codex 本地联审合并，用户负责分发。
