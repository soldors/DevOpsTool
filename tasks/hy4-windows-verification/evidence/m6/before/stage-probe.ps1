. 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/lib.ps1'
$tree = 'D:/Codes/DevOpsTool/.cache/hy4-windows-verification/review-c5a58a3b/baseline-inventory-review/candidate'
$logs = 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/evidence/before'
[IO.Directory]::CreateDirectory($logs) | Out-Null
$i = Invoke-InternalTests -Tree $tree -LogPath (Join-Path $logs 'internal.jsonl') -GoExe go -GoTestTimeoutSec 45 -WallTimeoutSec 60
$v = Invoke-GoVet -Tree $tree -LogPath (Join-Path $logs 'vet.log') -GoExe go -WallTimeoutSec 60
[pscustomobject]@{ PowerShell=$PSVersionTable.PSVersion.ToString(); InternalExit=$i.ExitCode; InternalConfirmed=$i.ExitConfirmed; InternalTimedOut=$i.TimedOut; VetExit=$v.ExitCode; VetConfirmed=$v.ExitConfirmed; VetTimedOut=$v.TimedOut } | ConvertTo-Json -Compress
