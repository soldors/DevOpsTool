. 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/lib.ps1'
$tree = 'D:/Codes/DevOpsTool/.cache/hy4-windows-verification/review-c5a58a3b/baseline-inventory-review/candidate'
$logs = 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/evidence/m6/exit-after'
[IO.Directory]::CreateDirectory($logs) | Out-Null
$i = Invoke-InternalTests -Tree $tree -LogPath (Join-Path $logs 'internal.jsonl') -GoExe go -GoTestTimeoutSec 45 -WallTimeoutSec 60
$v = Invoke-GoVet -Tree $tree -LogPath (Join-Path $logs 'vet.log') -GoExe go -WallTimeoutSec 60
$c = Invoke-TestChunk -Names @('TestGateFixture') -Tree 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/fixtures/gate-repo' -LogPath (Join-Path $logs 'chunk.jsonl') -GoExe go -GoTestTimeoutSec 45 -WallTimeoutSec 60
[pscustomobject]@{ PowerShell=$PSVersionTable.PSVersion.ToString(); ChunkExit=$c.ExitCode; ChunkSource=$c.ExitCodeSource; ChunkConfirmed=$c.ExitConfirmed; ChunkClean=$c.CleanupDone; InternalExit=$i.ExitCode; InternalSource=$i.ExitCodeSource; InternalConfirmed=$i.ExitConfirmed; InternalClean=$i.CleanupDone; VetExit=$v.ExitCode; VetSource=$v.ExitCodeSource; VetConfirmed=$v.ExitConfirmed; VetClean=$v.CleanupDone } | ConvertTo-Json -Compress
