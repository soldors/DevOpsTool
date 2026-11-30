# G98 · 审计归档/检索/导出最小复跑脚本。
$ErrorActionPreference = 'Stop'
Set-Location 'D:\Codes\DevOpsTool\.cache\glm-audit-retention\worktree'
Write-Output '=== 往返演示（事件→轮转→冷重开→分页→详情→导出→回读）==='
go test ./internal/core/audit -run TestDemoAuditRetentionRoundTrip -count=1 -v
if ($LASTEXITCODE -ne 0) { Write-Error '演示失败'; exit $LASTEXITCODE }
Write-Output '=== 多代归档与中断恢复 ==='
go test ./internal/core/audit -run 'TestMultiGeneration|TestRotateInterruption' -count=1 -v
if ($LASTEXITCODE -ne 0) { Write-Error '归档回归失败'; exit $LASTEXITCODE }
Write-Output '=== 快照检索与 10 万条测量 ==='
go test ./internal/core/audit -run 'TestSnapshot' -count=1
if ($LASTEXITCODE -ne 0) { Write-Error '快照回归失败'; exit $LASTEXITCODE }
go test ./internal/core/audit -run TestSnapshotBenchmark100K -count=1 -v
if ($LASTEXITCODE -ne 0) { Write-Error '10 万条测量失败'; exit $LASTEXITCODE }
Write-Output '=== 证据导出 ==='
go test ./internal/core/audit -run 'TestExport' -count=1 -v
if ($LASTEXITCODE -ne 0) { Write-Error '导出回归失败'; exit $LASTEXITCODE }
Write-Output '=== 上轮回归（API 重试 / SFTP / 审计既有）==='
go test ./internal/core/httpsvc ./internal/adapters/ssh ./internal/core/audit ./internal/core/workspace -count=1
if ($LASTEXITCODE -ne 0) { Write-Error '回归失败'; exit $LASTEXITCODE }
Write-Output '=== 演示完成 ==='
