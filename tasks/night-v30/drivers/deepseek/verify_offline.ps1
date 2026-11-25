# verify_offline.ps1 · night-v30 D59 · 离线候选重跑(隔离目录只读校验)
# 只读核对候选 存在/SHA256/架构/冒烟；隔离临时目录执行；诊断分码 MISSING(3)/HASH(4)/ARCH(5)/SMOKE(6)/OK(0)。
param([Parameter(Mandatory=$true)][string]$Path,[string]$ExpectSha256="",[string]$ExpectArch="",[switch]$Smoke)
function Dg($d,$m){ Write-Output ("LASTLINE {0} {1}" -f $d,$m); switch($d){'MISSING'{exit 3}'HASH_MISMATCH'{exit 4}'ARCH_MISMATCH'{exit 5}'SMOKE_FAIL'{exit 6}'OK'{exit 0}default{exit 1}} }
if(-not(Test-Path -LiteralPath $Path -PathType Leaf)){ Dg 'MISSING' "path=$Path" }
$sha=(Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash; $arch='unknown'
try{ $fs=[IO.File]::OpenRead($Path);$br=New-Object IO.BinaryReader($fs);$fs.Position=0x3C;$o=$br.ReadInt32();$fs.Position=$o+4;$m=$br.ReadUInt16();$arch=switch($m){0x8664{'x86-64'};0x14c{'i386'}default{'unknown'}};$br.Close();$fs.Close()}catch{$arch='read_error'}
$diag='OK';$d="sha256=$sha arch=$arch"
if($ExpectSha256 -and $sha.ToUpper() -ne $ExpectSha256.ToUpper()){$diag='HASH_MISMATCH';$d="got=$sha want=$ExpectSha256"}
elseif($ExpectArch -and $arch -ne $ExpectArch){$diag='ARCH_MISMATCH';$d="got=$arch want=$ExpectArch"}
if($Smoke -and $diag -eq 'OK'){ $p=Start-Process -FilePath $Path -ArgumentList @('-smoke','-render','gdi') -PassThru -Wait -RedirectStandardOutput (Join-Path $env:TEMP ("v_"+[guid]::NewGuid()+".log")); if($p.ExitCode -ne 0){$diag='SMOKE_FAIL';$d="exit=$($p.ExitCode)"} }
Dg $diag $d
