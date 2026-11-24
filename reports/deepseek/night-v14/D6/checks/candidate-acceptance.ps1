# D6 offline candidate acceptance tool (night-v14 DeepSeek)
# One-shot: collects host OS/arch/DPI, candidate PE arch, full SHA256, size, launch exit code,
# elapsed ms, -smoke result & last line; writes a JSON record and human summary.
# Usage: pwsh -NoProfile -File candidate-acceptance.ps1 -Exe <candidate.exe> [-Render gdi] [-OutDir <dir>]
param(
  [Parameter(Mandatory)][string]$Exe,
  [string]$Render = "gdi",
  [string]$OutDir = ""
)
$ErrorActionPreference = 'Stop'
if (!(Test-Path -LiteralPath $Exe -PathType Leaf)) { throw "candidate not found: $Exe" }
$exeFull = (Resolve-Path -LiteralPath $Exe).Path
$os = Get-CimInstance Win32_OperatingSystem
$osName = "$($os.Caption) build $($os.BuildNumber)"
$arch = $os.OSArchitecture
# host DPI
Add-Type -AssemblyName System.Windows.Forms
$g = [System.Drawing.Graphics]::FromHwnd([IntPtr]::Zero)
try { $hostDpi = [int][Math]::Round($g.DpiX) } catch { $hostDpi = 0 } finally { $g.Dispose() }
# candidate PE machine + SHA256 + size
$bytes = [IO.File]::ReadAllBytes($exeFull)
$peOff = [BitConverter]::ToInt32($bytes, 0x3C)
$machine = [BitConverter]::ToUInt16($bytes, $peOff + 4)
$peArch = switch ($machine) { 0x8664 { 'x86-64' } 0x14c { 'i386' } default { "0x$($machine.ToString('X'))" } }
$sha = (Get-FileHash -LiteralPath $exeFull -Algorithm SHA256).Hash
$size = (Get-Item -LiteralPath $exeFull).Length
# Launch -smoke. GUI-subsystem exes don't honor `&`/LASTEXITCODE; use Start-Process -Wait + redirect.
$sw = [Diagnostics.Stopwatch]::StartNew()
$tmpOut = [IO.Path]::GetTempFileName(); $tmpErr = [IO.Path]::GetTempFileName()
$proc = Start-Process -FilePath $exeFull -ArgumentList @('-smoke','-render',$Render) `
  -RedirectStandardOutput $tmpOut -RedirectStandardError $tmpErr -PassThru -Wait
$sw.Stop()
$code = $proc.ExitCode
$outText = (Get-Content -LiteralPath $tmpOut -Raw -ErrorAction SilentlyContinue) + (Get-Content -LiteralPath $tmpErr -Raw -ErrorAction SilentlyContinue)
Remove-Item -LiteralPath $tmpOut,$tmpErr -ErrorAction SilentlyContinue
$last = (($outText -split "`r?`n") | Where-Object { $_.Trim() } | Select-Object -Last 1)
$result = if ($code -eq 0 -and "$last" -match 'PASS') { 'PASS' } else { 'FAIL' }
$record = [ordered]@{
  tool='candidate-acceptance.ps1'; timestampUtc=(Get-Date).ToUniversalTime().ToString('o')
  hostOs=$osName; hostArch=$arch; hostDpi=$hostDpi; render=$Render
  candidate=$exeFull; candidatePeArch=$peArch; candidateSha256=$sha; candidateSizeBytes=$size
  launchExitCode=$code; launchMs=[int]$sw.ElapsedMilliseconds; smokeResult=$result; smokeLastLine="$last"
}
$json = $record | ConvertTo-Json -Depth 4
Write-Output $json
if ($OutDir) {
  if (!(Test-Path -LiteralPath $OutDir)) { New-Item -ItemType Directory -Force -Path $OutDir | Out-Null }
  $stamp = (Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ')
  $file = Join-Path $OutDir ("acceptance-" + [IO.Path]::GetFileNameWithoutExtension($exeFull) + "-$stamp.json")
  $json | Out-File -Encoding utf8 -LiteralPath $file
  Write-Output "WROTE $file"
}
if ($result -ne 'PASS') { exit 1 } else { exit 0 }
