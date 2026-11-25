# v32 GLM 联审收件

来源 v32-glm @ 06857e3a，工作树干净。整线 status.ps1 -Agent GLM -RequireComplete 实测 exit 1，五包均 REVIEW_GAP 50/50。

| 包 | 台账行 | 轮次格式错误 | 证据提交为 HEAD | 已存在的证据路径对应行 |
| --- | ---: | ---: | ---: | ---: |
| G32-01 | 50 | 50 | 50 | 50 |
| G32-02 | 50 | 50 | 50 | 0 |
| G32-03 | 50 | 50 | 50 | 0 |
| G32-04 | 50 | 50 | 50 | 0 |
| G32-05 | 50 | 50 | 50 | 0 |
| 合计 | 250 | 250 | 250 | 50 |

五包的 Test、Observation、Layer 序列相同。G32-01 现有日志为文本 suite 汇总，缺逐轮关联和命名 JSON 事件。G32-02 至 G32-05 缺 start 标签，五个 end 均指向 c089687f。逐包 FINAL 与 INTEGRATION 缺失，末包 end 早于整线 FINAL。

## 独立复验

- amd64／386 go build ./...、go vet ./... 通过。候选两文件 SHA256 和 Go 架构与回报一致。
- TestNV32G2AuthBindingLoopback、TestNV32G3MidTransferDisconnect、TestNV32G3OversizeLineRecovery、TestNV32G59CloseAuditTempFiles 定向运行通过。
- G59 本次读回了 SFTP 和 API 各一条记录。测试手工填入传输归属，未等待 HTTP 服务端收到请求或确认 SFTP 已写字节。断言只要求 SFTP 审计非空，缺具体 ID 唯一性、旧文件和临时文件断言。主线 TestNight30G59CloseAuditsLiveTransfers 已覆盖正常路由关停，本次复跑三次均通过。

本轮未合入来源分支。产品没有源文件改动。补交保留现有分支和标签作为原始交付记录，先以 G3351–G3355 五项真实证据建立有效检查点，再按包推进。已有回归可在实际重跑且断言匹配时引用，目标机或前台缺项应标 PARTIAL。
