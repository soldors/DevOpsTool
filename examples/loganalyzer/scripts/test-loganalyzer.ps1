[CmdletBinding()]
param(
    [string]$GoExe = 'go',
    [switch]$Bench
)
$ErrorActionPreference = 'Stop'
$module = Split-Path -Parent $PSScriptRoot
$go = (Get-Command $GoExe -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$saved = @{}
foreach ($n in 'CGO_ENABLED','GOWORK','GOOS','GOARCH','GOTOOLCHAIN','GOPROXY') {
    $saved[$n] = [Environment]::GetEnvironmentVariable($n)
}
Push-Location -LiteralPath $module
try {
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    $env:GOPROXY = 'off'
    & $go mod tidy -diff
    if ($LASTEXITCODE -ne 0) { throw 'go mod tidy -diff reported changes' }
    foreach ($arch in 'amd64', '386') {
        $env:GOARCH = $arch
        Write-Host "== $arch tests =="
        & $go vet -mod=readonly ./...
        if ($LASTEXITCODE -ne 0) { throw "$arch vet failed" }
        $tests = & $go test -mod=readonly -v -count=1 -timeout=180s ./...
        $status = $LASTEXITCODE
        $tests | Write-Output
        if ($status -ne 0) { throw "$arch tests failed" }
        foreach ($name in 'TestP37PublicImports','TestP37PageBoundaries','TestP37SearchAndFilter',
            'TestP37CancelAndReplace','TestP37ExportAtomic','TestP37Settings','TestP37IsolatedUI',
            'TestP37CommitBoundary','TestP37InFlightPageSize','TestP37LongRecordBoundaries') {
            if (!($tests -match "^--- PASS: $name ")) { throw "Missing LogAnalyzer check ($arch) $name" }
        }
        if ($Bench) {
            Write-Host "== $arch benchmarks =="
            & $go test -mod=readonly -count=1 -run '^$' -bench '^BenchmarkP37' -benchmem -benchtime=300ms -timeout=240s ./...
            if ($LASTEXITCODE -ne 0) { throw "$arch benchmarks failed" }
        }
        $outDir = Join-Path ([IO.Path]::GetTempPath()) ('p37-loganalyzer-' + [guid]::NewGuid().ToString('N'))
        [void][IO.Directory]::CreateDirectory($outDir)
        $exe = Join-Path $outDir "LogAnalyzer-$arch.exe"
        try {
            & $go build -mod=readonly -o $exe .
            if ($LASTEXITCODE -ne 0) { throw "$arch build failed" }
            $smoke = & $exe -smoke
            $status = $LASTEXITCODE
            $smoke | Write-Output
            if ($status -ne 0 -or !($smoke -match '^P37_SMOKE_PASS$')) { throw "$arch smoke failed" }
        } finally {
            [IO.File]::Delete($exe)
            [IO.Directory]::Delete($outDir)
        }
    }
} finally {
    Pop-Location
    foreach ($n in $saved.Keys) { [Environment]::SetEnvironmentVariable($n, $saved[$n]) }
}
