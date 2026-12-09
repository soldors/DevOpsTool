# API 调试工作台 · 夜间交付记录 (codex/api-workbench-overnight, 基线 dfe79816)

## 提交
- 76929cfb 阶段一：窄窗下超时选择器不随 cURL 撤下而消失（纯 apiToolbarRects + 测试）
- 68db5a17 阶段二：集合/请求 重命名/移动/删除（确认弹窗 + 右键菜单 + 重启持久化）
- 14f5b7c8 阶段二：历史单击选中、双击打开独立草稿（快照归属 + 失配提示 + 标签隔离）
- 0bd7d2d5 阶段三：cURL 导入、请求体类型(JSON/Raw/表单/multipart)真实 Content-Type、状态码/请求头/JSON 路径断言

## 验证命令与结果
- go vet ./...                      通过 (0)
- go test ./internal/...            通过
- go test ./internal/core/apicfg    通过
- go test ./internal/core/httpsvc   通过 (含回环 TLS/超时/截断/取消)
- go test ./cmd/opstool -run 'TestAPI|TestV41|TestG91|TestD31|TestD32|TestD33|TestD60|TestParseCurl|TestAPIBody*|TestEvaluateAPIAsserts|...'  通过
- go test ./cmd/opstool (全量)      仅 2 项预先存在的 DIB 排布 flake：
    TestSQLSplittersShareHandleFeedback / TestSnippetManagerKeepsItsWindowDuringAddAndEdit
    —— 二者单独运行通过；在基线 dfe79816 上全量运行同样失败（已核实），与本轮改动无关。
- scripts/build.ps1                x64 + x86 构建成功
- dist\OpsTool-Demo-x64.exe -smoke -render gdi   exit 0
- dist\OpsTool-Demo-x86.exe -smoke -render gdi   exit 0

## 产物
- dist\OpsTool-Demo-x64.exe  36,966,400 B  SHA256 67E405815C4B8EC1BBD33F26BBCFC65363C6E1BCD53DEE4CE8F7677E64B9F094
- dist\OpsTool-Demo-x86.exe  28,758,016 B  SHA256 360A8D9C9746404638466101A8CA7BEA9CEA1FDD46E8B559BF87AB9079FE44D9

## 未完成 / 未验证
- 集合「文件夹（子文件夹）」层级：当前集合为单层（集合 → 请求）；未引入子文件夹节点。
- 原生界面（拖拽/下拉/弹窗）的实机人工验收：本会话无交互式桌面，仅完成单测与 GDI 冒烟；
  亮/暗 ×100%/125% DPI 的真实拖动/弹窗行为待人工复核。
- 断言的可视化编辑入口（增删改断言的 UI）：断言已持久化并在响应底部显示「N/M 通过」汇总，
  但未提供逐条断言的编辑面板（只有存储/评估/显示链路）。
- 用户手动发起的集合顺序批量执行与取消（可选末项）：未实现。
- 迟到响应/切换标签的隔离已由既有 D31/D30 测试覆盖；本轮未改其逻辑。
