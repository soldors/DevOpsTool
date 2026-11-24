# verify_candidate.ps1 · day-v28 D25 · 候选离线复验(只读 SHA256/架构/冒烟) + 诊断区分
#
# 只读核对候选产物：存在性、SHA256、PE 架构、可选 -smoke 启动日志。诊断可区分：
#   MISSING(缺产物) / HASH_MISMATCH / ARCH_MISMATCH / SMOKE_FAIL / OK。不修改候选、不写系统目录。
# 退出码：OK=0；其余对应非0。输出首行 LASTLINE <DIAG> ...
param(
  [Parameter(Mandatory=$true)][string]$Path,
  [string]$ExpectSha256 = "",
  [string]$ExpectArch = "",        # i386 | x86-64
  [switch]$Smoke                   # 若给则尝试以 -smoke 启动并检查退出码
)
function Diag($d,$msg){ Write-Output ("LASTLINE {0} {1}" -f $d,$msg); switch($d){ 'MISSING'{exit 3} 'HASH_MISMATCH'{exit 4} 'ARCH_MISMATCH'{exit 5} 'SMOKE_FAIL'{exit 6} 'OK'{exit 0} default{exit 1} } }

if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { Diag 'MISSING' "path=$Path" }
$sha = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash
$arch = 'unknown'
try {
  $fs = [IO.File]::OpenRead($Path)
  $br = New-Object IO.BinaryReader($fs)
  $fs.Position = 0x3C; $peOff = $br.ReadInt32()
  $fs.Position = $peOff + 4; $machine = $br.ReadUInt16()
  $arch = switch($machine){ 0x8664 {'x86-64'}; 0x14c {'i386'} default {'unknown'} }
  $br.Close(); $fs.Close()
} catch { $arch = 'read_error' }

$diag = 'OK'; $detail = "sha256=$sha arch=$arch"
if ($ExpectSha256 -and ($sha.ToUpper() -ne $ExpectSha256.ToUpper())) { $diag = 'HASH_MISMATCH'; $detail = "got=$sha want=$ExpectSha256" }
elseif ($ExpectArch -and ($arch -ne $ExpectArch)) { $diag = 'ARCH_MISMATCH'; $detail = "got=$arch want=$ExpectArch" }
if ($Smoke -and $diag -eq 'OK') {
  $p = Start-Process -FilePath $Path -ArgumentList @('-smoke','-render','gdi') -PassThru -Wait -RedirectStandardOutput (Join-Path $env:TEMP ("vsmoke_"+[guid]::NewGuid()+".log"))
  if ($p.ExitCode -ne 0) { $diag = 'SMOKE_FAIL'; $detail = "exit=$($p.ExitCode)" }
}
Diag $diag $detail
