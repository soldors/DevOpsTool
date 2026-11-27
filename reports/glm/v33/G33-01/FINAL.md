# G33-01 FINAL · API 工作稿、参数编辑与保存恢复（v33 线首包）

日期：2026-11-26　分支：v33-glm　前置：v32-G32-05-end（2af83220）
基线：v33-glm-baseline = v33-G33-01-start = 队列契约提交 8456ed14

## 结果

50 行 = 50 PASS，无 PARTIAL/BLOCKED。minimumLayer 的 G3603/G3604/G3643 均以 LOCAL 满足。

## LOCAL 真机证据

- G3603/G3604：URL 中部点击光标落点与 Home/End/方向/Delete 键编辑（截图 7 张）。
- G3643：深浅主题截图仅采自有窗口，深色审计页含真实 ssh-session + sftp-download 两行。
- G3644：剪贴板独立进程读回 masked 摘要（真实下载前置行成立，第 1 次步进命中，
  leak=False）——v32 线 G3515 的 PARTIAL 场景本轮以完整前置达成 PASS。

## 缺陷修复（修前修后）

- Enter 发送接线（G3647）：修前零出站（v32 G3435 转录），修后 `TestNV32G3435EnterSendWiring`
  回环 200 且响应归属 reqID 非零；WM_CHAR 通道双发防回归负例通过。

## 证据组

E1–E10 十组提交（每五轮一组，SHA 见 git log）：
G3601-05 / G3606-10 / G3611-15 / G3616-20 / G3621-25 / G3626-30 / G3631-35 /
G3636-40 / G3641-45 / G3646-50。

## 已知缺口

无。目标机轮次不在本包任务书范围。
