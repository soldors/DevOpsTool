# G651/G670 · 连接表单入口对照

| 入口 | Demo | live |
| --- | --- | --- |
| 新建 | asset-new → connDialog（演示列表） | openConnDialog（apicfg/assets） |
| 编辑 | asset-detail → inspector | editLiveConnection(AssetID) |
| 测试 | conn-test（合成反馈） | testLiveConnection（真实只读会话） |
| 保存 | conn-save → 演示列表 | saveLiveConnection（原子落盘+回滚） |
| 关闭 | conn-cancel/closePopup | 同 + cancelLiveConnTest |
