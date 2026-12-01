. 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/lib.ps1'
$tree = 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/fixtures/gate-repo'
$logs = 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/evidence/before'
[IO.Directory]::CreateDirectory($logs) | Out-Null
$r = Invoke-TestChunk -Names @('TestGateFixture') -Tree $tree -LogPath (Join-Path $logs 'chunk.jsonl') -GoExe go -GoTestTimeoutSec 45 -WallTimeoutSec 60
[pscustomobject]@{ PowerShell=$PSVersionTable.PSVersion.ToString(); Exit=$r.ExitCode; Source=$r.ExitCodeSource; Confirmed=$r.ExitConfirmed; TimedOut=$r.TimedOut; CleanupDone=$r.CleanupDone; Status=$r.Status.TestGateFixture } | ConvertTo-Json -Compress
