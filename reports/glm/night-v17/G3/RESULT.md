# G3 · SFTP 双传输进度与单项取消
## 状态：PASS
## 层级：STATE
双会话独立进度/完成语义/迟到取消事件按 uiID+transferID 守卫丢弃——全 PASS（TestNV17G3DualTransferProgress）。
onLiveTransferState 只作用于匹配会话与传输 ID，s1 进度不受 s0 终态波及。
