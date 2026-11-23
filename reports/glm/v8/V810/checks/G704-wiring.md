# G704 · Codex 合并复验（优先级）
1. interaction_windows.go：api-url 点击传 relX → apiURLEditStartAt；方向键/Delete → apiURLCaret*/apiURLDeleteAt（V802）。
2. ops_windows.go：saveAnyFileDialog 首部 hook 2 行（V804 G593）。
3. interaction_windows.go：audit-copy-summary dispatch（V806 G632）。
4. chrome/native WM_CLOSE → sshShutdownAll（V710 G468/V532）。
5. 共享字段：apiState {urlCaret,urlView}（V802）。
