# verify_candidate.ps1 · v31 D31-05 离线候选校验（只读）
#
# 只读核对候选：存在 / SHA256 / PE 架构 / 可选冒烟。诊断分码，便于 CI：
#   OK=0, MISSING=3, HASH_MISMATCH=4, ARCH_MISMATCH=5, SMOKE_FAIL=6, SMOKE_TIMEOUT=7
# 不做前台抢占；冒烟以 -smoke -render gdi 静默运行并设超时；超时仅结束本次启动的进程。
param(
  [Parameter(Mandatory=$true)][string]$Path,
  [string]$ExpectSha256 = "",
  [ValidateSet("", "x86-64", "i386")][string]$ExpectArch = "",
  [switch]$Smoke,
  [int]$SmokeTimeoutSec = 30
)
function Diagnose($code, $msg) {
  Write-Output ("LASTLINE {0} {1}" -f $code, $msg)
  switch ($code) {
    'OK'            { exit 0 }
    'MISSING'       { exit 3 }
    'HASH_MISMATCH' { exit 4 }
    'ARCH_MISMATCH' { exit 5 }
    'SMOKE_FAIL'    { exit 6 }
    'SMOKE_TIMEOUT' { exit 7 }
    default         { exit 1 }
  }
}
if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
  Diagnose 'MISSING' ("path={0}" -f $Path)
}
$sha = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash
$arch = 'unknown'
try {
  $fs = [IO.File]::OpenRead($Path)
  $br = New-Object IO.BinaryReader($fs)
  $fs.Position = 0x3C; $peOff = $br.ReadInt32()
  $fs.Position = $peOff + 4; $machine = $br.ReadUInt16()
  $br.Close(); $fs.Close()
  $arch = switch ($machine) { 0x8664 { 'x86-64' } 0x14c { 'i386' } default { 'unknown' } }
} catch { $arch = 'read_error' }

if ($ExpectSha256 -and ($sha.ToUpper() -ne $ExpectSha256.ToUpper())) {
  Diagnose 'HASH_MISMATCH' ("got={0} want={1}" -f $sha, $ExpectSha256)
}
if ($ExpectArch -and ($arch -ne $ExpectArch)) {
  Diagnose 'ARCH_MISMATCH' ("got={0} want={1}" -f $arch, $ExpectArch)
}
if ($Smoke) {
  $log = Join-Path $env:TEMP ("v31-smoke-" + [guid]::NewGuid().ToString('N') + ".log")
  $proc = Start-Process -FilePath $Path -ArgumentList @('-smoke', '-render', 'gdi') `
    -RedirectStandardOutput $log -PassThru -WindowStyle Hidden
  if (-not $proc.WaitForExit($SmokeTimeoutSec * 1000)) {
    # 超时仅清理本次启动的进程
    try { Stop-Process -Id $proc.Id -Force -ErrorAction Stop } catch {}
    Diagnose 'SMOKE_TIMEOUT' ("pid={0} timeout={1}s log={2}" -f $proc.Id, $SmokeTimeoutSec, $log)
  }
  if ($proc.ExitCode -ne 0) {
    Diagnose 'SMOKE_FAIL' ("exit={0} log={1}" -f $proc.ExitCode, $log)
  }
}
$osInfo = 'unknown'
try {
  $os = Get-CimInstance Win32_OperatingSystem -ErrorAction Stop
  $osInfo = ("{0} build{1}" -f $os.Caption, $os.BuildNumber)
} catch { $osInfo = [Environment]::OSVersion.VersionString }
$dpiInfo = 'unknown'
try {
  $dpi = (Get-ItemProperty -Path 'HKCU:\Control Panel\Desktop\WindowMetrics' -Name AppliedDPI -ErrorAction Stop).AppliedDPI
  $dpiInfo = ("{0}dpi(={1}%)" -f $dpi, [int]([double]$dpi / 96 * 100))
} catch { $dpiInfo = 'unknown' }
Diagnose 'OK' ("sha256={0} arch={1} os={2} dpi={3}" -f $sha, $arch, $osInfo, $dpiInfo)
