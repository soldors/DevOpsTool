<#
Deterministic fake `go test -json` used ONLY by scripts/verify/selftest.ps1.
Honours the same argv contract as Invoke-TestChunk. Behaviour is keyed off the
test names embedded in the -run regex so the self-test can assert each class:

  FakePass*        -> emit pass
  FakeFail*        -> emit fail, exit 1
  FakeSkip*        -> emit skip
  FakeHang*        -> spawn a child, write its PID, then sleep (tests cleanup)
  FakePartial*     -> emit run only, exit 2 (partial log / interrupted)
  FakeNoMatch*     -> emit start only, no Test events, exit 0
  FakeBadExit*     -> emit run+pass but exit 7 (error exit code)
  FakeInfra*       -> write build error to stderr, no Test events, exit 1
#>
param([Parameter(ValueFromRemainingArguments=$true)][string[]]$RestArgs)

$runPattern = ''
for ($i=0; $i -lt $RestArgs.Count; $i++) {
    if ($RestArgs[$i] -eq '-run' -and ($i+1) -lt $RestArgs.Count) { $runPattern = $RestArgs[$i+1] }
}
# Extract bare names from ^(A|B|C)$ style pattern
$names = @()
$inner = $runPattern -replace '^\^','' -replace '\$$',''
if ($inner -match '^\((.*)\)$') { $inner = $Matches[1] }
if ($inner) {
    $names = @($inner -split '\|' | ForEach-Object { ($_ -replace '\\(.)','$1').Trim() } | Where-Object { $_ })
}

function Emit($obj) { [Console]::Out.WriteLine(($obj | ConvertTo-Json -Compress)) }
$ts = (Get-Date).ToString('o')
Emit ([pscustomobject]@{ Time=$ts; Action='start'; Package='fixture/fake' })

$exitCode = 0
foreach ($n in $names) {
    $key = $n -replace '^\^|\$$',''
    # A real `go test -run` with no matches emits no `run` event at all.
    if ($key -notlike 'FakeNoMatch*') {
        Emit ([pscustomobject]@{ Time=$ts; Action='run'; Package='fixture/fake'; Test=$key })
    }
    if ($key -like 'FakeFail*') {
        Emit ([pscustomobject]@{ Time=$ts; Action='output'; Package='fixture/fake'; Test=$key; Output="--- FAIL: $key (0.00s)`n" })
        Emit ([pscustomobject]@{ Time=$ts; Action='fail'; Package='fixture/fake'; Test=$key; Elapsed=0 })
        $exitCode = 1
    } elseif ($key -like 'FakeSkip*') {
        Emit ([pscustomobject]@{ Time=$ts; Action='skip'; Package='fixture/fake'; Test=$key; Elapsed=0 })
    } elseif ($key -like 'FakePass*') {
        Emit ([pscustomobject]@{ Time=$ts; Action='pass'; Package='fixture/fake'; Test=$key; Elapsed=0 })
    } elseif ($key -like 'FakeHang*') {
        # Spawn a real child so cleanup can be verified by PID.
        $pidFile = Join-Path $env:TEMP 'hy4-fixture-child.pid'
        $child = Start-Process -FilePath 'powershell.exe' -ArgumentList @('-NoProfile','-Command','Start-Sleep -Seconds 120') -PassThru -WindowStyle Hidden
        [System.IO.File]::WriteAllText($pidFile, [string]$child.Id)
        [Console]::Out.Flush()
        Start-Sleep -Seconds 120
    } elseif ($key -like '*LooseChild*') {
        # Root exits immediately after emitting pass. The child deliberately does
        # NOT inherit the redirected pipe, so drain finishes; the job cleanup
        # must still wait/verify the child is gone before CleanupDone=true.
        Emit ([pscustomobject]@{ Time=$ts; Action='pass'; Package='fixture/fake'; Test=$key; Elapsed=0 })
        [Console]::Out.Flush()
        $child = Start-Process -FilePath 'powershell.exe' -ArgumentList @('-NoProfile','-Command','Start-Sleep -Seconds 120') -PassThru -WindowStyle Hidden
        if ($env:HY4_ORPHAN_PID_FILE) { [System.IO.File]::WriteAllText($env:HY4_ORPHAN_PID_FILE, [string]$child.Id) }
        exit 0
    } elseif ($key -like '*Orphan*') {
        # Root exits immediately after emitting pass, but a descendant keeps
        # running and inherits the redirected stdout handle. The runner must not
        # report success until the drain and descendant cleanup both finish.
        Emit ([pscustomobject]@{ Time=$ts; Action='pass'; Package='fixture/fake'; Test=$key; Elapsed=0 })
        [Console]::Out.Flush()
        $child = Start-Process -FilePath 'powershell.exe' -ArgumentList @('-NoProfile','-Command','Start-Sleep -Seconds 120') -PassThru -NoNewWindow
        if ($env:HY4_ORPHAN_PID_FILE) { [System.IO.File]::WriteAllText($env:HY4_ORPHAN_PID_FILE, [string]$child.Id) }
        exit 0
    } elseif ($key -like 'FakePartial*') {
        [Console]::Out.Flush()
        $exitCode = 2
    } elseif ($key -like 'FakeBadExit*') {
        Emit ([pscustomobject]@{ Time=$ts; Action='pass'; Package='fixture/fake'; Test=$key; Elapsed=0 })
        $exitCode = 7
    } elseif ($key -like 'FakeInfra*') {
        [Console]::Error.WriteLine('fixture/fake [build failed]: cannot find package')
        $exitCode = 1
    } else {
        # FakeNoMatch or unknown: start only, no terminal event.
    }
}
[Console]::Out.Flush()
if ($env:HY4_FIXTURE_EXIT_FILE) {
    [System.IO.File]::WriteAllText($env:HY4_FIXTURE_EXIT_FILE, [string]$exitCode)
}
exit $exitCode
