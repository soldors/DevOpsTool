# Add diagnostic hooks to conventional top-level tests in temporary compiler
# overlays only. Serial attribution requires tests without concurrent subtests.
param(
    [Parameter(Mandatory=$true)][string] $OutDir,
    [string] $Run = '^Test',
    [int] $Count = 1
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$out = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutDir)
New-Item -ItemType Directory -Path $out | Out-Null
$overlay = Join-Path $out 'overlay.json'
$utf8 = [Text.UTF8Encoding]::new($false)
$files = @{}
$rx = [regex]'(?m)^func (Test[A-Z0-9]\w*)\((\w+) \*testing\.T\) \{'
foreach ($f in Get-ChildItem -LiteralPath (Join-Path $repo 'cmd/opstool') -Filter '*_test.go') {
    $src = [IO.File]::ReadAllText($f.FullName)
    if (!$rx.IsMatch($src)) { continue }
    $dest = Join-Path $out $f.Name
    [IO.File]::WriteAllText($dest, $rx.Replace($src, '$0 if $2.Name() == "$1" { p23Trace($2) };'), $utf8)
    $files[$f.FullName] = $dest
}
[IO.File]::WriteAllText($overlay, (@{Replace=$files} | ConvertTo-Json -Depth 3), $utf8)
$old = $env:OPSTOOL_GDI_DIAG
$oldLog = $env:OPSTOOL_GDI_LOG
try {
    $env:OPSTOOL_GDI_DIAG = Join-Path $out 'samples.csv'
    $env:OPSTOOL_GDI_LOG = Join-Path $out 'totals.txt'
    & "$PSScriptRoot/run-test-hidden.ps1" "-overlay=$overlay" -run $Run "-count=$Count" -parallel=1
    $code = $LASTEXITCODE
    $starts = @{}
    $deltas = foreach ($r in Import-Csv -LiteralPath $env:OPSTOOL_GDI_DIAG) {
        if ($r.stage -notmatch '^(enter|leave):(Test\w+)$') { continue }
        $key = $r.pid + '/' + $Matches[2]
        if ($Matches[1] -eq 'enter') { $starts[$key] = $r; continue }
        $b = $starts[$key]
        if (!$b) { throw "unpaired sample $key" }
        [pscustomobject]@{pid=$r.pid;test=$Matches[2];start=$b.at;end=$r.at;gdi=([int]$r.gdi-[int]$b.gdi);user=([int]$r.user-[int]$b.user);private_delta=([long]$r.private_bytes-[long]$b.private_bytes);heap_delta=([long]$r.heap_alloc-[long]$b.heap_alloc)}
        $starts.Remove($key)
    }
    if (!$deltas -or $starts.Count) { throw "incomplete trace, test exit $code" }
    $deltas | Export-Csv -NoTypeInformation -Encoding UTF8 -LiteralPath (Join-Path $out 'deltas.csv')
    exit $code
} finally {
    $env:OPSTOOL_GDI_DIAG = $old
    $env:OPSTOOL_GDI_LOG = $oldLog
}
