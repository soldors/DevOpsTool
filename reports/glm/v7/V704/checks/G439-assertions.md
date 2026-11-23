# G439 · 三组归档断言（V704）

1. **旧代事件隔离**：迟到目录/传输事件按 uiID+generation+transferID 守卫丢弃（G453/G460）。
2. **下载取消不成目标文件**：适配层各相位取消套件 + 用户文件保护（CancelKeepsUserFileReadable/OriginalFile）。
3. **覆盖确认**：显式覆盖（Overwrite 选项）与取消/失败/保留原文件区分（TestDownloadOverwriteExistingTarget）。
