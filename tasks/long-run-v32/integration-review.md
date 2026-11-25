# v32 DeepSeek 与 GLM 联审

整线机检均退出 0。下表是来源台账的状态，联审覆盖以实际断言和实机条件为准。

| 来源 | 可追溯提交 | 收件 | 台账 |
| --- | --- | --- | --- |
| DeepSeek v32 | 24aad632，末包标签 v32-D32-05-end | 250/250 | 207 PASS，43 PARTIAL |
| GLM v32 修复仓库 | 2af83220，主仓来源分支 v32-glm-reviewed-source | 250/250 | 236 PASS，14 PARTIAL |

## 合入产品与定向回归

- 主题切换释放旧图标位图，下一帧按新主题按需重建。深色品牌小图标使用 Primary 与 PrimaryText，原 Accent 和白色约 2.27:1，改后约 4.80:1。主按钮既有颜色继续适用。
- 保留主线上按旧焦点身份恢复查找框的逻辑。DeepSeek 替换补丁的负例在再次重绘时会从连接选择抢回查找焦点，集成回归明确覆盖该情况。当前机 paintprobe 验证空白移动 200 次重绘增量为 0，GDI 句柄 104 到 103。
- API URL 编辑态的 WM_KEYDOWN Enter 发起一笔请求。WM_CHAR Return 不会重复发送。请求正文的 WM_CHAR Return 插入换行，IME 活跃时保留组合输入处理。回环测试独立计数验证只发送一次。
- 原分支的大量测试和驱动保留为来源证据。主线已有确定性在途 SFTP 关停回归，本轮在两种架构复跑。联审只引入所采用行为的定向测试。

## 待处理及证据限制

- D3526 指向 Scintilla 原生 Pane 在外部 UIA 树以文档正文作为 Name。自绘 provider 的脱敏断言覆盖范围较窄。需验证原生节点命名和读屏文本能力后再交付。
- G3488 的另存为取消后实体 Enter 重开仍需同一窗口的独占前台复跑。现有 Enter 白名单含 sftp-download。
- G3508 和 G3509 的老日志仍无法对应坏行后续写去重与操作系统文件占用两项。分别需要坏行后实际追加／去重和持有独占文件句柄后释放／重试的原始证据。
- Win7 SP1 x86 用户旧验收仅对应 a2be99f。新候选的真实目标机、输入法、读屏与跨 DPI 等仍按当前候选补验。

## 候选

集成源码 6bfcfd48。从干净源码构建标准与 Win7 的 x64／x86 四份候选，PE 和 SHA256 已清点，本机 GDI 冒烟均为 0。paintprobe 和 keyboardprobe 通过。候选清单、完整哈希和日志留在 .cache/long-run-v32/codex-integration/dist/。

全量测试重跑通过，go vet 和 x86 定向回归通过。此前全量复跑一次命中既有 TestD2RerunAfterCancel 的时序断言，状态已经从 Connecting 进入 Running。该用例在原主线定向重复 100 次未复现。
