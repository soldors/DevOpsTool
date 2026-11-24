# d44_selftest.ps1 · night-v30 D44 · 截图归属自测(自建同名假窗，验证 PID/可见/消失拒绝，失配退出不误伤)
$ErrorActionPreference='Stop'
$drv=Join-Path $PSScriptRoot 'capture_attribution.ps1'
Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing
$code=@'
using System;using System.Windows.Forms;
public class Fake{ [STAThread] public static void Main(){ Application.EnableVisualStyles();
 var f=new Form(); f.Text="N30Fake 同名测试窗"; f.Width=360; f.Height=240; Application.Run(f);}}
'@
$exe=Join-Path $env:TEMP 'n30fake.exe'; $src=Join-Path $env:TEMP 'n30fake.cs'
Set-Content $src $code -Encoding UTF8
$csc=Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
if(-not(Test-Path $csc)){$csc=Join-Path $env:WINDIR 'Microsoft.NET\Framework\v4.0.30319\csc.exe'}
& $csc /nologo /target:winexe "/out:$exe" $src | Out-Null
if(-not(Test-Path $exe)){ Write-Output "SELFTEST SKIP cannot compile"; exit 3 }
Get-Process n30fake -EA SilentlyContinue|Stop-Process -Force -EA SilentlyContinue
$p=Start-Process $exe -PassThru; Start-Sleep -Milliseconds 800
$r=@()
try{
 $o1=& pwsh -NoProfile -File $drv -Title 'N30Fake' -TimeoutMs 2000; $c1=$LASTEXITCODE
 $r+="go exit=$c1 $($o1|Select-Object -Last 1)"
 $o2=& pwsh -NoProfile -File $drv -Title 'N30Fake' -TargetPid 1 -TimeoutMs 1500; $c2=$LASTEXITCODE
 $r+="pidmismatch exit=$c2 $($o2|Select-Object -Last 1)"
 $o3=& pwsh -NoProfile -File $drv -Title 'NoSuch_ZZZ' -TimeoutMs 800; $c3=$LASTEXITCODE
 $r+="gone exit=$c3 $($o3|Select-Object -Last 1)"
}finally{ if(-not $p.HasExited){$p.Kill()} }
$ok=($c1 -eq 0 -and $o1 -match 'GO' -and $o1 -match 'captures=0') -and ($c2 -eq 2 -and $o2 -match 'REFUSE' -and $o2 -match 'captures=0') -and ($c3 -eq 2 -and $o3 -match 'REFUSE' -and $o3 -match 'captures=0')
$r|ForEach-Object{Write-Output $_}; Write-Output "SELFTEST_RESULT=$ok"; if(-not $ok){exit 1}; exit 0
