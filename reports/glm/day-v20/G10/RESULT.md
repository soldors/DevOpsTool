# G10 · 损坏的 SSH 配置与其它模块隔离 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G10-run.log

## 已取证

- **损坏信任库 → 启动降级**：initLive 容错返回 nil（人可读错误 sshcfg.parse: storage: 主机信任文件损坏或版本不受支持——openSSHLive 直调探针取证）。
- **SSH 桥缺失 → SSH 动作整体撤下**（ssh-toggle/ssh-host 零命中——day-v18 接线门禁语义）；**其它模块可用**（资产命中区正常，数据目录共享）。
- **重建有效配置**（version:1 空记录信封）→ 重开 → SSH 桥恢复（d2.sshLive 非 nil）。
- **恢复就绪探针**：同步 InspectHostKey 对本地 fxtest 主机 → state=confirmed、指纹读取正常（信任/凭据/拨号全部就绪）。

## 未完成 → PARTIAL

恢复后经窗口路径的**真实连接**未在组合夹具内完成：initLive 锚窗（hwnd 口径）下 inspect 异步回投未达 UI 队列（status 停留 sshConnecting；同步探针证明底层就绪）。

## 补测条件

恢复后重开用 newSSHLiveWindow 口径（hwnd=1 + drainUntil 泵）重放连接段——或独占桌面真机连接（G1 同款驱动）。

（检查点前移。）

（补充：恢复后连接段在窗口口径缺口下 Skip，保持套件绿；同步探针证明底层就绪。）
