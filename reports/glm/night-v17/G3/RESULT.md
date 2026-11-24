# G3 · SFTP 双传输进度与单项取消 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G3-run.log

## 结论

真实 fxtest 回环 SFTP：

- **真实传输 ID**：三笔传输 ID 独立（xfers-2c1f72… / xfers-669732… / xfers-966807…）。
- **阶段事件**：完成传输事件序列 `[running, succeeded]`。
- **单项取消**：并发两笔 stall 慢下载中取消 B → 终态 `canceled`，A 独立回收 `canceled`，互不波及。
- **取消后临时文件计数**：B 目标目录 0 个残留文件。
- **成功文件 SHA256**：fast.log 读回 SHA256=`105dcac4…75d0ce` 与源内容一致。
- **当前窗归属（UI 守卫）**：headless 注入验证 onLiveTransferState——会话 0 完成/迟到取消事件不改变会话 1 进度（uiID+transferID 双归属）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G3DualTransferProgress' -v` → exit 0（见证据日志）。

## 注入与原生区分

下载目标目录为测试注入选址（TempDir）；传输本体为真实回环 SFTP 协议。原生另存为对话框前台操作沿用 night-v14 G1 既有缺项记录（GetSaveFileName 需前台），不属本项验收件。

## 补测条件

无（进度百分比的界面绘制由既有 v10/v16 回归覆盖；本项验收件全部为真实回环取证）。
