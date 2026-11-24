# day-v23 DeepSeek 联审

派发基线 `b3a4647`，来源分支 `day-v23-deepseek` @ `fbc41b0`。D1–D10 逐项收件均 READY，源报告为 6 PASS、4 PARTIAL。集成提交纳入审定源码和定向回归，原始报告、日志和截图留在来源分支。

## 产品改动

- **SQL 资源栏（D1）。** 正式绘制与回归共用一套行布局。生产只读和已绑定徽标靠右排列，两行长文字按各自可用区域省略，命中标签保留完整名称。覆盖常规及紧凑侧栏、96/120/144 DPI。
- **Scintilla 状态（D2）。** 切换时保存实际 anchor、caret、首可见行及草稿。新建替换子窗在重排后恢复，存活子窗沿用自己的状态。缩短草稿后将位置夹到合法 UTF-8 边界。真实子窗测试还复现了已有的长度消息编号错误，911 字节的 SQL 被截成 83 字节。已改用 `SCI_GETTEXTLENGTH`，复验完整草稿、反向选区、首可见行为零以及相邻会话。 [Scintilla 长度和选区文档](https://www.scintilla.org/ScintillaDoc.html#SCI_GETTEXTLENGTH)
- **SQL 资源树（D3）。** 绘制生成的连接和对象行可进入 Tab 焦点链，Enter 展开连接或打开对象详情。浏览过程中执行目标和当前 RunID 保持原值。连接选择器打开时忽略陈旧资源行焦点。

## 核验与待验

- **UIA（D4）。** 原始日志证明两架构接收器各收到目标测试实例的 2 条属性、4 条结构、4 条焦点回调。原始证据不足以证明实例 B 同时产生事件时的隔离。原工具对 SAFEARRAY 用了错误的维度索引并忽略错误返回，因此旧日志里的空 RuntimeID 不能用于归因。修正后用离屏参考夹具对照，旧接收器两架构均输出 `[]`，新接收器均读取到目标 PID 的 ChildRemoved ID，末项与夹具的子项编号 42 一致。OpsTool 自身的 ChildRemoved 参数、双实例同时发事件仍需用修正版工具复验。实验 UIA 开关沿用当前默认。 [SAFEARRAY 边界 API](https://learn.microsoft.com/en-us/windows/win32/api/oleauto/nf-oleauto-safearraygetlbound) · [UIA 结构回调](https://learn.microsoft.com/en-us/windows/win32/api/uiautomationclient/nf-uiautomationclient-iuiautomationstructurechangedeventhandler-handlestructurechangedevent)
- **导出及窗口（D5/D7/D10）。** 新增选择期间切换结果页的回焦回归。既有标题栏回归随全量测试通过。来源分支的真实 GDI 探针记录 20 次无效化全部完成双缓冲绘制、200 次空白移动零重绘，GDI 句柄 104→103。本轮保留前台对话框回焦为 PARTIAL。
- **目标环境（D6/D8/D9）。** 真实微软拼音组合输入、独立 Win7 SP1/Win10、异 DPI 跨屏、RDP 和 Narrator 待相应环境验证。

## 本地复验

通过 `go test ./... -count=1`、`go vet ./...`、`go vet -tags live ./...`、x64/x86 `go build ./...` 及两架构 `TestD23` 定向测试。独立参考夹具和新旧接收器均通过 MSVC x64/x86 编译与离屏运行，进程退出码均为 0。
