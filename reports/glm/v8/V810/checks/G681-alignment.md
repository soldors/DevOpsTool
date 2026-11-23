# G681 · v8 四包对齐（V802-V808）

| 包 | 新增入口/变更 | 共享接线 | 终态验证 |
| --- | --- | --- | --- |
| V802 | URL 定位编辑（点击/插入/删除/移动/横滚/每请求恢复） | urlCaret/urlView 字段；api-url 点击传 relX；方向键/Delete 路由 | TestV802* 11 项 |
| V804 | 真实回环下载 E2E（字节/哈希/覆盖/取消） | saveAnyFileDialog hook 2 行 | TestV804* 4 项 |
| V806 | 审计复制摘要按钮 + 长摘要预览 | audit-copy-summary dispatch | TestV806* 5 项 |
| V808 | 零产品改动（验证主导） | conn-save validate（v6 G374 沿用） | TestV808* 6 项 |
