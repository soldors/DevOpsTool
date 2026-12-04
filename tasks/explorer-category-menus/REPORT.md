# SQL 对象浏览器分类目录右键菜单 · 交付报告

## 基准与提交

| 项 | 值 |
| --- | --- |
| 本地 main（基线） | `000c8b22c3cc24b6c78016a94ac9ae2bd445e983` |
| 任务分支 | `codex/deepseek-explorer-category-menus` |
| M1–M2 提交 | `929c140b4f0c1d07df65d079831dfff3c96ebe72` |
| M3 提交 | `3677b7e9bd2e33fa0ac6887ef110421954017148` |
| 报告/证据提交（最终 HEAD） | 见联审回报 |

工作树：`D:/Codes/DevOpsTool/.cache/deepseek-explorer-category-menus/worktree`。开工核对 HEAD/分支/干净状态与 `AGENT.md`，全程只在该任务分支本地提交；main 未改动、未推送。

## 交付内容

### M1 通用菜单

六个分类（视图/函数/存储过程/触发器/序列/同义词）读取 `node.request.Kind` 识别类型，作用域来自 `request.Parent`（连接、库、Schema、父对象），不使用显示标签。每个分类都有：

- 刷新（F5）
- 展开/折叠本分类（按 `open` 禁用对应项）
- 筛选本分类… / 清除分类筛选（仅在有筛选时出现）
- 排序方式：名称升序/降序（勾选绑定该分类的 `request.Descending`）
- 在该范围新建查询（无标签空态也可用）
- 视图分类额外提供“查找视图…”

`changeExplorerGroup` 统一处理表分类与六个对象分类：取消在途加载、清空旧子节点、把 Search/Descending 冻结进 request 后从第一页重读。每笔目录加载携带 `requestKey`（连接 + 分类 + 父对象 + 筛选 + 排序）；响应返回时不匹配即丢弃，清除筛选或切换上下文后的迟到响应不会覆盖当前状态。表分类原有菜单、单对象菜单、结果右键与路由保持不变。

### M2 分类专属动作

- 视图：新建视图草稿、查找视图；选中对象后的预览/查看定义沿用原菜单。
- 函数/存储过程：各自创建草稿；单对象菜单继续复用 `call-template`、调试入口和重载签名标签。
- 触发器：先输入关联表/视图，再生成包含父对象的创建草稿。
- 序列：PostgreSQL/SQL Server/Oracle 创建草稿；MySQL 无此对象，不显示创建项。
- 同义词：SQL Server/Oracle 先命名再填目标对象；PostgreSQL/MySQL 不显示。
- 所有创建只打开新标签，不自动执行；执行仍走现有只读/确认规则。分类层没有批量执行、批量删除、导入或空间统计。

### M3 分类定义导出

菜单项“导出本分类定义 (.sql)…”只出现在能力矩阵允许的组合。导出冻结连接、库、Schema、分类、当前筛选与排序，用 `collectStructureEntries` 逐页取完全部可见对象，再按对象读取 `ExplorerDefinition`：

- 重载键 = Kind + Name + OID + Signature + Parent，保证同名重载分别保留；
- 触发器头部保留 `ON <父对象>`；
- 明确返回导出数量与跳过原因（无定义、权限失败、分类不符、重复对象等）；
- 复用 `writeExplorerDefinition`（临时文件 + `MoveFileEx` 原子替换），取消/失败时目标文件保持原样；
- 分类脚本上限 32 MiB。

## 方言能力矩阵

`创建` = 菜单提供创建草稿；`导出` = 提供分类定义导出。

| 分类 | PostgreSQL | SQL Server | MySQL | Oracle |
| --- | --- | --- | --- | --- |
| 视图 | 创建 / 导出 | 创建 / 导出 | 创建 / 导出 | 创建 / 导出 |
| 函数 | 创建 / 导出 | 创建 / 导出 | 创建 / 导出 | 创建 / 导出 |
| 存储过程 | 创建 / 导出 | 创建 / 导出 | 创建 / 导出 | 创建 / 导出 |
| 触发器 | 创建 / 导出 | 创建 / 导出 | 创建 / —（适配器只有 SHOW CREATE TABLE/VIEW/ROUTINE，未接 SHOW CREATE TRIGGER） | 创建 / —（DBMS_METADATA 分支未覆盖触发器） |
| 序列 | 创建 / 导出 | 创建 / 导出 | — | 创建 / —（定义读取未覆盖序列） |
| 同义词 | — | 创建 / 导出 | — | 创建 / —（定义读取未覆盖同义词） |

缺少创建能力时不显示该项；缺少定义能力时仍交付完整通用菜单，只隐藏导出项。以上限制来自现有 adapter 实现，不做超出能力的承诺。

## 验证结果

### 定向回归（最终 SHA）

34 项通过/跳过，0 失败，覆盖：

- 六类分类菜单、方言能力矩阵、筛选/清除/排序禁用态；
- 跨页筛选/排序、重载与触发器父对象导出、跳过原因、取消保留目标、原子写入；
- 无标签空态新建查询、菜单打开后切换会话仍绑定原对象树；
- 鼠标点击与键盘 Enter 路由；
- 表分类菜单、结果右键、结果快照隔离、对象详情、对象浏览器纵横滚动条、结果网格滚动条。

命令：

```powershell
go test ./cmd/opstool -run '<34 项正则>' -count=1 -v -timeout 300s
```

证据：`evidence/targeted-tests.log`。

### 隔离真库

| 用例 | 结果 |
| --- | --- |
| `TestCategoryExportLiveLocalDB`（LocalDB，独立实例） | PASS 13.0s：视图/函数/存储过程/触发器/序列/同义词逐个导出并核对内容、父对象与原子落盘 |
| `TestExplorerContextLiveLocalDB`（既有上下文真库回归） | PASS 13.2s |
| `TestExplorerContextLivePostgres`（隔离 PostgreSQL） | PASS 3.9s |

证据：`evidence/live-tests.log`。MySQL/Oracle 无可用隔离实例，未做真库复验（见未验项）。

### 编译/静态检查/构建

| 项目 | 结果 |
| --- | --- |
| `go test ./internal/...` | 全部通过 |
| `go vet ./...` | exit 0 |
| `scripts/build.ps1 -Arch all` | exit 0 |
| x64 GDI smoke | exit 0，36,096,512 bytes，`5372402FBB00344CFAFCEEEDF744FA1027906401651E8BC86339C2B55FD1323A` |
| x86 GDI smoke | exit 0，27,942,400 bytes，`D4451BACC9ADE15DF07E4BEF4BC0E9F8F92E59BE47E2FA5EFE85F65D06CE57CE` |

证据：`evidence/build.log`、`evidence/smoke-x64.log`、`evidence/smoke-x86.log`。

### 实测失败/环境限制（如实记录）

- `go test ./cmd/opstool` 全量套件在本机不稳定：基线 `000c8b22` 上同样在 900s 超时（桌面/剪贴板类用例挂起），候选与基线都会出现；不作为本次功能判定依据，改用定向用例。
- `TestWorkAreaAtPointHandlesNegativeAndRightScreens` 在基线与候选均失败（多屏工作区取值 0..1707，与菜单无关，环境既有失败）。
- 全量套件运行中 `TestExplorerScrollbarsWithoutQueryTabs` 曾因 DIB 资源耗尽失败，单独运行与定向组合均通过。
- MySQL/Oracle 分类定义导出只做能力矩阵与模板/单元测试，未接真库；SQL Server/PostgreSQL 已用隔离实例覆盖。

## 未验

- MySQL、Oracle 真库的分类定义内容与权限矩阵。
- 真实窗口截图与 IME/读屏/RDP 下的分类菜单交互（本次用内存 DIB 绘制与命中测试验证视觉/路由）。
- 触发器父对象输入仅支持当前 Schema 下的表/视图名称；跨 Schema 需在草稿中手工补全。
- 导出上限 32 MiB 与 20,000 对象限制沿用现有结构导出实现；超限会明确失败并保留目标文件。

## 证据

`tasks/explorer-category-menus/evidence/`：定向回归、真库、构建与 GDI smoke 日志。
