# G442/G438 · DevTools R04/R10 采纳记录

参考：`internal/modules/ssh_terminal/`（workspace.go closeTab/Shutdown/shutdownTabsConcurrently、sftp_engine.go DownloadWithProgress/copyAware、workspace_shutdown_test.go）。

## 读过的真实代码

- `closeTab(id)`：按精确 ID 移除；活动索引按邻居回落（越界→末页，前段删除→左移）；移除页 Shutdown；空列表自动补新页；重新 activate 以恢复键盘焦点（注释：关页后第一下按键会打在空气上）。
- `Shutdown`/`shutdownTabsConcurrently`：并发跑完所有 stops 并聚合错误。
- `DownloadWithProgress`/`copyAware`：拷贝过程响应 ctx 取消；进度回调。

## 采纳方式与落点

1. **邻居焦点回落**：OpsTool `closeSSHSession` 已实现同语义（index<active→左移、越界→末页）——V704 测试 G446 钉住并补「关闭后有效邻居输入可达」断言（对齐 DevTools 的键盘焦点恢复注释）。
2. **并发停机**：OpsTool 关闭路径为逐会话 cancelSSHWork+disconnect（同步）；shutdownTabsConcurrently 的并发聚合在窗口级关停属共享外壳（Codex），本线保持逐会话并复验幂等（G448）。
3. **下载取消**：copyAware 等价能力由适配层 `ssh.Transfer.Cancel` 各相位取消套件覆盖（CancelAtDial/Subsystem/Read、KeepsOriginalFile）；UI 侧归属守卫 onLiveTransferState（id+pending）钉住错会话/迟到事件（G453/G460）。
4. **进度语义**：Total>0 按比例；未知总长不定长；0 字节完成=1（G457）。

## 差异

- DevTools 页签为控件态；OpsTool 会话为数据态+每帧命中（语义一致，实现层不同）。
- DevTools closeTab 空列表自动补新页；OpsTool 空列表=空态+新建入口（用户原型行为）。
