# v33 G33-01 补证 · G3609/G3610/G3640 LOCAL（真实应用保存→磁盘读回→旧代次不污染）
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W33S {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W33S]::SetProcessDPIAware()
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path (Join-Path $Evidence "G3609-3610-3640-real-save-disk.log") -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W33S]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W33S+RECT
        [void][W33S]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        if ($wd -le 0 -or $ht -le 0) { Log "shot $name skipped"; return }
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $shots = Join-Path $Evidence "..\shots"
        New-Item -ItemType Directory -Force -Path $shots | Out-Null
        $bmp.Save((Join-Path $shots "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log ("shot shots/{0}.png {1}x{2}" -f $name, $wd, $ht)
    } catch { Log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) {
    $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
    [void][W33S]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W33S]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W33S]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function VKey([IntPtr]$h, [int]$vk) {
    [void][W33S]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W33S]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
}
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) {
    $d = (Get-Date).AddSeconds($s)
    while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }
    return [IntPtr]::Zero
}
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_savework"
if (Test-Path $work) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $work | Out-Null
$dataDir = Join-Path $work "datadir"
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

$log = Join-Path $Evidence "G3609-3610-3640-real-save-disk.log"
Set-Content -Path $log -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-module","api","-size","1280x800","-forcedpi","96","-data-dir",$dataDir `
    -RedirectStandardOutput (Join-Path $work "app.out.log") -RedirectStandardError (Join-Path $work "app.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { Log "FAIL window absent"; throw "窗口未出现" }
$app.Refresh()
Log ("hwnd={0} pid={1}" -f $hwnd, $app.Id)
Start-Sleep -Milliseconds 900

# v1：清空 URL → 键入 v1 地址 → 保存
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
VKey $hwnd 0x23
for ($i = 0; $i -lt 60; $i++) { Char $hwnd 0x08 }
$url1 = "https://v33-local.example/g3609-v1"
foreach ($c in $url1.ToCharArray()) { Char $hwnd $c }
Log ("typed v1 URL ({0} chars)" -f $url1.Length)
Shot "g3609-01-v1-typed" $hwnd
ClickClient $hwnd 713 72   # 保存
Start-Sleep -Seconds 2
Log "save clicked (v1)"
$api = Join-Path $dataDir "api.json"
$apiText = ""
if (Test-Path $api) {
    $apiText = Get-Content $api -Raw -Encoding UTF8
    Log ("disk api.json after v1 save: len={0} contains-v1={1}" -f $apiText.Length, $apiText.Contains("g3609-v1"))
} else { Log "disk api.json absent after v1 save" }
Shot "g3609-02-after-save" $hwnd

# v2：改地址再保存 → 磁盘应为 v2（旧代次不污染）
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
VKey $hwnd 0x23
for ($i = 0; $i -lt 40; $i++) { Char $hwnd 0x08 }
$url2 = "https://v33-local.example/g3640-v2"
foreach ($c in $url2.ToCharArray()) { Char $hwnd $c }
Log ("typed v2 URL ({0} chars)" -f $url2.Length)
ClickClient $hwnd 713 72
Start-Sleep -Seconds 2
Log "save clicked (v2)"
if (Test-Path $api) {
    $apiText = Get-Content $api -Raw -Encoding UTF8
    Log ("disk api.json after v2 save: contains-v1={0} contains-v2={1}" -f $apiText.Contains("g3609-v1"), $apiText.Contains("g3640-v2"))
}
Shot "g3610-01-reopen-state" $hwnd

# 冷重开：第二实例读同一数据目录（G3610 保存后读回一致）
if ($app.MainWindowHandle -ne [IntPtr]::Zero) { [void][W33S]::PostMessageW($app.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
$app.Refresh()
Log ("app exited={0} exitcode={1}" -f $app.HasExited, $(if ($app.HasExited) { $app.ExitCode } else { "TIMEOUT" }))
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-module","api","-size","1280x800","-forcedpi","96","-data-dir",$dataDir `
    -RedirectStandardOutput (Join-Path $work "app2.out.log") -RedirectStandardError (Join-Path $work "app2.err.log") -PassThru
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -ne [IntPtr]::Zero) {
    Log ("cold-reopen hwnd={0} pid={1}" -f $hwnd2, $app2.Id)
    Start-Sleep -Milliseconds 1200
    Shot "g3610-02-cold-reopen" $hwnd2
}
if ($app2.MainWindowHandle -ne [IntPtr]::Zero) { [void][W33S]::PostMessageW($app2.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
$dead = (Get-Date).AddSeconds(15)
while (-not $app2.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
$app2.Refresh()
Log ("app2 exited={0} exitcode={1}" -f $app2.HasExited, $(if ($app2.HasExited) { $app2.ExitCode } else { "TIMEOUT" }))
Log "PHASE COMPLETE"
Write-Host "DRIVER COMPLETE"
