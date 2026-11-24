# d25_selftest.ps1 · day-v28 D25 · 候选离线复验自测(干净临时目录，区分 MISSING/HASH_MISMATCH/ARCH_MISMATCH/OK)
$ErrorActionPreference = 'Stop'
$verify = Join-Path $PSScriptRoot 'verify_candidate.ps1'
$dir = Join-Path $env:TEMP ("d25_"+[guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $dir -Force | Out-Null
$real = Join-Path $dir 'cand.exe'
Copy-Item -LiteralPath (Join-Path $env:WINDIR 'System32\notepad.exe') -Destination $real -EA Stop
$sha = (Get-FileHash -LiteralPath $real -Algorithm SHA256).Hash
$arch = 'x86-64'
try { $fs=[IO.File]::OpenRead($real); $br=New-Object IO.BinaryReader($fs); $fs.Position=0x3C; $o=$br.ReadInt32(); $fs.Position=$o+4; $m=$br.ReadUInt16(); $arch = switch($m){0x8664{'x86-64'};0x14c{'i386'};default{'unknown'}}; $br.Close();$fs.Close() } catch {}

$r = @()
# 1) MISSING
$o1 = & pwsh -NoProfile -File $verify -Path (Join-Path $dir 'nope.exe'); $c1=$LASTEXITCODE
$r += "missing exit=$c1 $($o1|Select-Object -Last 1)"
# 2) HASH_MISMATCH
$o2 = & pwsh -NoProfile -File $verify -Path $real -ExpectSha256 'DEADBEEF'; $c2=$LASTEXITCODE
$r += "hash exit=$c2 $($o2|Select-Object -Last 1)"
# 3) ARCH_MISMATCH (force wrong arch)
$wrongArch = if($arch -eq 'x86-64'){'i386'}else{'x86-64'}
$o3 = & pwsh -NoProfile -File $verify -Path $real -ExpectArch $wrongArch; $c3=$LASTEXITCODE
$r += "arch exit=$c3 $($o3|Select-Object -Last 1)"
# 4) OK (correct sha+arch, no smoke)
$o4 = & pwsh -NoProfile -File $verify -Path $real -ExpectSha256 $sha -ExpectArch $arch; $c4=$LASTEXITCODE
$r += "ok exit=$c4 $($o4|Select-Object -Last 1)"

$ok = ($c1 -eq 3 -and $o1 -match 'MISSING') -and ($c2 -eq 4 -and $o2 -match 'HASH_MISMATCH') -and ($c3 -eq 5 -and $o3 -match 'ARCH_MISMATCH') -and ($c4 -eq 0 -and $o4 -match 'OK')
$r | ForEach-Object { Write-Output $_ }
Write-Output "SELFTEST_RESULT=$ok"
Remove-Item -LiteralPath $dir -Recurse -Force -EA SilentlyContinue
if (-not $ok) { exit 1 }
exit 0
