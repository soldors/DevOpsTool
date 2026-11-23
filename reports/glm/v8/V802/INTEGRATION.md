# V802 · 集成契约

## 共享字段 diff
- `apiState += {urlCaret int32, urlView int32}`（URL 定位编辑状态；每请求恢复经 apiWorkingDraft）。
- `apiWorkingDraft += {urlCaret, urlView}`（本线文件）。

## 接线申请（Codex）
1. `case "api-url"`（鼠标）：调用 `d.apiURLEditStartAt(relX)`（relX=点击 x − 输入框文本原点 x），本线提供 urlCaretFromX 映射。
2. `onKeyDown`：URL 编辑焦点时 Left/Right/Home/End/Delete → apiURLCaretMove/Home/End/apiURLDeleteAt（本线处理器）。
3. IME 提交文本经 applyTextToFocus 已在光标处插入（无需改）。

## 复验
`go test ./cmd/opstool/ -run "TestV802|TestV602" -v`；探针；接线后 E2E：点击 URL 中段→光标→输入→发送快照归属。
