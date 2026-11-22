# D51–D80 可复跑原生验收入口
# 用法：在仓库根目录执行  pwsh -File reports/deepseek/v3/accept.ps1 [-Group all|baseline|api|ssh|sftp]
# 说明：本脚本把 build/vet/test/冒烟/探针串成一次可复跑的验收。
# 沙箱注意：不要给 go 调用加 `2>&1 |` 管道（会触发命名管道越权失败）；直接执行即可。
param([string]$Group = "all")

$ErrorActionPreference = "Stop"
$repo = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..")).Path
Set-Location $repo
$env:GOCACHE = Join-Path $repo ".gocache"
$env:GOTMPDIR = Join-Path $repo ".gotmp"
New-Item -ItemType Directory -Force $env:GOTMPDIR | Out-Null

function Step($name, [scriptblock]$cmd) {
  Write-Host "=== $name ==="
  & $cmd
  $code = $LASTEXITCODE
  Write-Host "[$name] exit=$code"
  return $code
}

$fail = 0

if ($Group -eq "all" -or $Group -eq "baseline") {
  if ((Step "go build ./..." { go build ./... }) -ne 0) { $fail++ }
  if ((Step "go vet ./..." { go vet ./... }) -ne 0) { $fail++ }
  if ((Step "go test ./..." { go test ./... }) -ne 0) { $fail++ }
  if ((Step "smoke gdi" { go run ./cmd/opstool -smoke -render gdi }) -ne 0) { $fail++ }
  if ((Step "smoke d2d" { go run ./cmd/opstool -smoke -render d2d }) -ne 0) { $fail++ }
  if ((Step "paintprobe" { go run ./cmd/opstool -render gdi -paintprobe }) -ne 0) { $fail++ }
  if ((Step "keyboardprobe" { go run ./cmd/opstool -keyboardprobe }) -ne 0) { $fail++ }
}

if ($Group -eq "all" -or $Group -eq "api") {
  if ((Step "api regression" { go test ./cmd/opstool/ -run 'TestD3|TestD6|TestAPIGate' }) -ne 0) { $fail++ }
}

if ($Group -eq "all" -or $Group -eq "ssh" -or $Group -eq "sftp") {
  if ((Step "ssh/sftp regression" { go test ./cmd/opstool/ -run 'TestD4|TestD6|TestD7' }) -ne 0) { $fail++ }
}

Write-Host "=== RESULT: $(if ($fail -eq 0) { 'PASS' } else { "FAIL($fail)" }) ==="
exit $fail
