# D3391 · 按指定 HTML 对照标题栏/侧栏/首帧留白/主要按钮
对照对象：`tasks/long-run-v4/reference/deepseek_html_20261121_a12ad3.html`。
| 元素 | 原型 | 实现 | 依据 |
| 标题栏 | 顶部品牌 + 六模块导航 + 主题/设置 + 三窗控 | 同结构，hitCaption 空白区、hitClient 控件 | D3366/D3367 命中；D3390 截图 |
| 侧栏 | 对象浏览器，紧凑档变窄 | sidebarDefault/sidebarCompact 按逻辑宽切换 | D3359/D3375 |
| 首帧留白 | 居中，四周等距 | 实测 margins L=R=T=B | D3356 |
| 主要按钮 | 主操作使用强调色底 + 主按钮文字 | PrimaryText 在强调底上对比达标（深色已修） | D3392 |
差异：未发现结构偏离；深色主题主按钮文字对比度为本次修正项。
