# C3347 · 证据层级与未覆盖环境审计

## 50 轮预期分布

- 状态：PASS 48、PARTIAL 0、BLOCKED 2。
- 层级：LOOPBACK 21、INJECT 11、BUILD 6、SOURCE 8、LOCAL 4。
- BLOCKED：C3333 amd64 Race 链接工具链不完整；C3334 windows/386 不支持 Race。
- 所有 PASS 的 Go 定向轮均有精确 Test 名和 JSON run/pass；构建/源码/本地记录轮使用对应文本、Markdown 或 JSON 构建证据。

## 层级核对

- LOOPBACK：PG15.3/PG16.3 临时集群、回环端口、合成数据；明确记录真实查询、权限、取消、池恢复和 CSV。
- INJECT：确定性的取消、终态、阶段故障和恢复；不冒充真实磁盘/UI/数据库故障。
- BUILD：单核多轮、CPU 矩阵、双架构执行、全量回归、vet、Race 编译探针。
- SOURCE：接口、调用方、fallback、标签、基线、夹具和交接核对；不声称运行期行为。
- LOCAL：本机日志审计、标签连续性和复跑脚本实际执行。

## 未覆盖环境

- 无完整 MinGW/Windows SDK Race 链接工具链；Zig 尝试停在 `WaitOnAddress`/`WakeByAddressSingle`/`WakeByAddressAll` 未定义。
- windows/386 明确不支持 Race；不使用普通并发 PASS 替代。
- 当前无 Win7 SP1 x86 目标机；C3337 只检查构建入口和说明，未声称当前候选新实机结果。
- 未执行 RDP、锁屏、真实 IME、Narrator、实体按键或独立 Win10/Win11 目标机；C31-05 无 UI 改动。
- 100%/125% 仅是 C3295 的应用参数契约模拟，不是真实 DPI 切换。

## 复跑条件

- amd64 Race：提供完整 C 编译/链接工具链，设置 `CGO_ENABLED=1`，执行 `TestV31C31Lifecycle` 与 `TestV31C31EndToEnd`。
- Win7：授权 Win7 SP1 x86 目标机、匹配 go-win7 SDK，构建 `-Win7 -Arch 386` 并记录候选 SHA 与冷启/关闭再启。
