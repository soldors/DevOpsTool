# d19_selftest.ps1 · day-v28 D19 · 前台驱动归属校验自测(本轮自建同名窗，拒绝分支不做输入/不误伤)
$ErrorActionPreference = 'Stop'
$driver = Join-Path $PSScriptRoot 'foreground_driver.ps1'

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
# 自建一个受控窗口(标题含 D19Decoy)，独立进程承载以便 PID 归属可测
$code = @'
using System; using System.Windows.Forms;
public class Decoy {
  [STAThread] public static void Main() {
    Application.EnableVisualStyles();
    var f = new Form(); f.Text = "D19Decoy 受控测试窗"; f.Width = 400; f.Height = 300;
    Application.Run(f);
  }
}
'@
$exe = Join-Path $env:TEMP 'd19decoy.exe'
$src = Join-Path $env:TEMP 'd19decoy.cs'
Set-Content -Path $src -Value $code -Encoding UTF8
$csc = Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
if (-not (Test-Path $csc)) { $csc = Join-Path $env:WINDIR 'Microsoft.NET\Framework\v4.0.30319\csc.exe' }
& $csc /nologo /target:winexe "/out:$exe" $src | Out-Null
if (-not (Test-Path $exe)) { Write-Output "SELFTEST SKIP cannot compile decoy"; exit 3 }

Get-Process d19decoy -EA SilentlyContinue | Stop-Process -Force -EA SilentlyContinue
$proc = Start-Process -FilePath $exe -PassThru
Start-Sleep -Milliseconds 800
$result = @()
try {
  # 1) 标题匹配(不限定 pid) → GO exit0 actions=0
  $o1 = & pwsh -NoProfile -File $driver -Title 'D19Decoy' -TimeoutMs 2000; $c1 = $LASTEXITCODE
  $result += "case1_GO exit=$c1 line=$($o1 | Select-Object -Last 1)"
  # 2) 错误 PID(1，必不等于窗口 pid) → REFUSE pid_mismatch，actions=0
  $o2 = & pwsh -NoProfile -File $driver -Title 'D19Decoy' -TargetPid 1 -TimeoutMs 1500; $c2 = $LASTEXITCODE
  $result += "case2_PIDMISMATCH exit=$c2 line=$($o2 | Select-Object -Last 1)"
  # 3) 不存在标题 → REFUSE gone(timeout)
  $o3 = & pwsh -NoProfile -File $driver -Title 'NoSuchTitle_ZZZ' -TimeoutMs 800; $c3 = $LASTEXITCODE
  $result += "case3_GONE exit=$c3 line=$($o3 | Select-Object -Last 1)"
} finally {
  if (-not $proc.HasExited) { $proc.Kill() }
}
# 断言：case1 exit0 GO actions=0；case2/case3 非0 REFUSE actions=0
$ok = ($c1 -eq 0) -and ($o1 -match 'GO') -and ($o1 -match 'actions=0') -and
      ($c2 -ne 0) -and ($o2 -match 'REFUSE') -and ($o2 -match 'actions=0') -and ($c2 -eq 2) -and
      ($c3 -ne 0) -and ($o3 -match 'REFUSE') -and ($o3 -match 'actions=0')
$result | ForEach-Object { Write-Output $_ }
Write-Output "SELFTEST_RESULT=$ok"
if (-not $ok) { exit 1 }
exit 0



