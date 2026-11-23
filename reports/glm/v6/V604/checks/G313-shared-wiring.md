# G313 · SSH/SFTP 共享动作与实例生命周期需求（V604）

## 生命周期（现状，全部经回环/套件验证）

| 阶段 | 路径 | 保护 |
| --- | --- | --- |
| 打开 | `newSSHSession` → `connectSSH` → live `inspectAndPrompt`（指纹先行） | gen++、awaitTrust |
| 信任 | `confirmHostKey` / `rejectHostKey`（变更=只阻断） | trust store 持久化（fxtest TrustPersistence） |
| 传输 | `sshLive.writeInput` / `download`（temp+rename，取消保持用户文件） | 取消句柄 per session |
| 断开 | `ssh-toggle` → live disconnect；UI 保留现场 | 迟到事件 gen 守卫 |
| 关闭 | `closeSSHSession` → `cancelSSHWork` + live disconnect | 其它会话不受影响 |
| 窗口关闭 | cancelSSHWork + CloseConns（adapter 套件覆盖） | 资源释放 |

## 需共享动作/路由（Codex）

1. 无新增共享动作：本包全部走既有 `ssh-*`/`sftp-*`/`hostkey-*` 动作与 sshLive 方法。
2. 建议项（非阻塞）：`ssh-sess-close` 进入 Enter 白名单（现仅鼠标）；Esc 在指纹弹层已接线（rejectHostKey+restoreFocus）。
3. `saveAnyFileDialog` 下载路径需要桌面交互（G310）：headless 只能状态机级验证；实机 E2E 见 FINAL 待验。

## 边界风险

- 多会话并发下载归属由 `browseOwner{uiID,generation}` + sftpCancel 逐会话管理；共享路由若新增全局取消，需逐会话广播。
- Demo `mockDirEntries` 进入未预置目录会清空列表（演示行为，live 不受影响）。
