# D6 Win10 candidate offline acceptance package (day-v18 DeepSeek)
# Bundles a one-command acceptance runner + manual checklist a tester copies to a Win10 machine.
# Runner emits: host OS/build/arch/DPI, candidate PE arch + SHA256 + size, launch exit code, elapsed,
# -smoke result. TARGET-level only when run ON the target Win10; on the build machine it's LOCAL.
param([Parameter(Mandatory)][string]$Exe, [string]$Render="gdi", [string]$OutDir="")
$ErrorActionPreference='Stop'
if (!(Test-Path -LiteralPath $Exe -PathType Leaf)) { throw "candidate not found: $Exe" }
$exe=(Resolve-Path -LiteralPath $Exe).Path
$os=Get-CimInstance Win32_OperatingSystem
Add-Type -AssemblyName System.Windows.Forms
$g=[System.Drawing.Graphics]::FromHwnd([IntPtr]::Zero); try{$dpi=[int][Math]::Round($g.DpiX)}catch{$dpi=0}finally{$g.Dispose()}
$b=[IO.File]::ReadAllBytes($exe); $o=[BitConverter]::ToInt32($b,0x3C); $m=[BitConverter]::ToUInt16($b,$o+4)
$pe=switch($m){0x8664{'x86-64'};0x14c{'i386'};default{"0x$($m.ToString('X'))"}}
$sha=(Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash; $size=(Get-Item -LiteralPath $exe).Length
$sw=[Diagnostics.Stopwatch]::StartNew(); $tO=[IO.Path]::GetTempFileName(); $tE=[IO.Path]::GetTempFileName()
$p=Start-Process -FilePath $exe -ArgumentList @('-smoke','-render',$Render) -RedirectStandardOutput $tO -RedirectStandardError $tE -PassThru -Wait
$sw.Stop(); $code=$p.ExitCode
$txt=(Get-Content -LiteralPath $tO -Raw -ErrorAction SilentlyContinue)+(Get-Content -LiteralPath $tE -Raw -ErrorAction SilentlyContinue)
Remove-Item $tO,$tE -ErrorAction SilentlyContinue
$last=(($txt -split "`r?`n")|Where-Object{$_.Trim()}|Select-Object -Last 1)
$result=if($code -eq 0 -and "$last" -match 'PASS'){'PASS'}else{'FAIL'}
$rec=[ordered]@{ tool='candidate-acceptance.ps1'; tsUtc=(Get-Date).ToUniversalTime().ToString('o')
  hostOs="$($os.Caption) build $($os.BuildNumber)"; hostArch=$os.OSArchitecture; hostDpi=$dpi; render=$Render
  candidate=$exe; peArch=$pe; sha256=$sha; sizeBytes=$size
  launchExitCode=$code; launchMs=[int]$sw.ElapsedMilliseconds; smokeResult=$result; smokeLastLine="$last"
  note='TARGET only if run on target Win10; on build machine this is LOCAL' }
$json=$rec|ConvertTo-Json -Depth 4; Write-Output $json
if($OutDir){ if(!(Test-Path $OutDir)){New-Item -ItemType Directory -Force $OutDir|Out-Null}
  $f=Join-Path $OutDir ("acceptance-"+[IO.Path]::GetFileNameWithoutExtension($exe)+"-"+(Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ')+".json")
  $json|Out-File -Encoding utf8 $f; Write-Output "WROTE $f" }
if($result -ne 'PASS'){exit 1}else{exit 0}
