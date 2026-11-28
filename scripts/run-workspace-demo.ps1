# G87 · 工作区备份/迁移/恢复最小消费者复跑脚本。
$ErrorActionPreference = 'Stop'
Set-Location 'D:\Codes\DevOpsTool\.cache\glm-workspace-recovery\worktree'
Write-Output '=== 工作区往返演示（源 → 包 → 预检 → 应用 → 冷重开 → 补凭据提示）==='
go test ./internal/core/workspace -run TestDemoWorkspaceRecoveryRoundTrip -count=1 -v
if ($LASTEXITCODE -ne 0) { Write-Error '演示失败'; exit $LASTEXITCODE }
Write-Output '=== 迁移中断恢复（真实子进程 + 故障注入）==='
go test ./internal/core/apicfg -run 'TestMigrate' -count=1 -v
if ($LASTEXITCODE -ne 0) { Write-Error '迁移回归失败'; exit $LASTEXITCODE }
Write-Output '=== 上一轮回归（API 重试 / SFTP / 审计）==='
go test ./internal/core/httpsvc ./internal/adapters/ssh ./internal/core/audit -count=1
if ($LASTEXITCODE -ne 0) { Write-Error '回归失败'; exit $LASTEXITCODE }
Write-Output '=== 演示完成 ==='
