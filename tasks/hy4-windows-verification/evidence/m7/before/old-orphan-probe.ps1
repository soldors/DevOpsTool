. 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/pre-m7/scripts/verify/lib.ps1'
$env:HY4_ORPHAN_PID_FILE = 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/evidence/m7/before/orphan/orphan.pid'
Remove-Item $env:HY4_ORPHAN_PID_FILE -Force -ErrorAction SilentlyContinue
$r = Invoke-TestChunk -Names @('TestFakeOrphanOne') -Tree 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/fixtures/gate-repo' -LogPath 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/evidence/m7/before/orphan/orphan.jsonl' -RunnerScript 'D:/Codes/DevOpsTool/.cache/deepseek-hy4-gate-closeout/worktree/scripts/verify/fixtures/fake-go.ps1' -GoTestTimeoutSec 1 -WallTimeoutSec 3
$pidv = if (Test-Path $env:HY4_ORPHAN_PID_FILE) { (Get-Content $env:HY4_ORPHAN_PID_FILE).Trim() } else { '' }
$alive = if ($pidv) { [bool](Get-Process -Id ([int]$pidv) -ErrorAction SilentlyContinue) } else { $false }
[pscustomobject]@{ PS=$PSVersionTable.PSVersion.ToString(); Exit=$r.ExitCode; TimedOut=$r.TimedOut; CleanupDone=$r.CleanupDone; Status=$r.Status.TestFakeOrphanOne; ChildPid=$pidv; ChildAlive=$alive } | ConvertTo-Json -Compress
if ($pidv) { & taskkill /PID ([int]$pidv) /T /F 2>$null | Out-Null }
