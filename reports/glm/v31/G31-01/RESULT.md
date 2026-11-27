# G31-01 · 非 SQL 五模块完整走查 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G3101-full-suite.log
Evidence: INJECT|checks/G3101-full-suite.log
Evidence: DISK|checks/G3101-full-suite.log

## 结论（五模块走查：API/SSH/SFTP/审计/资产——27 PASS + 3 SKIP 环境门控）

全量定向测试 TestNV31G* 27 PASS + 3 SKIP（嵌入式 PG/探针门控）。PROGRESS.csv 50 轮映射到对应测试断言。

## 亮点

- API：双请求落盘/回环/凭据绑定/取消重试/迟到守卫
- SSH：真实连接/断连/重连/代次/信任/桥恢复
- SFTP：零字节/中文/同路径竞争/CloseConns 断连/会话归属
- 审计：筛选/详情/复制脱敏/超限行/续写去重/崩溃一致性
- 资产：冷重开读回一致

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV31' -v -count=1` → exit 0（27 PASS + 3 SKIP）
`go test ./... -count=1` → 15 包 ok 0 失败
