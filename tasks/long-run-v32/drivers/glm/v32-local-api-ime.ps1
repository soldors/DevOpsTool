# v32 G32-02 · G3440 LOCAL：真实中文组合进 URL 与正文（提交/取消归属）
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
public class W32I {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32I]::SetProcessDPIAware()
$log = Join-Path $Evidence "G3440-real-api-ime-composition.log"
Set-Content -Path $log -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $log -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W32I]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32I+RECT
        [void][W32I]::GetWindowRect($hwnd, [ref]$r)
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
    [void][W32I]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32I]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W32I]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function VKey([IntPtr]$h, [int]$vk) {
    [void][W32I]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W32I]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
}
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) {
    $d = (Get-Date).AddSeconds($s)
    while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }
    return [IntPtr]::Zero
}
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_imework"
New-Item -ItemType Directory -Force -Path $work | Out-Null
$dataDir = Join-Path $work "g3440-datadir"
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-module","api","-apitab","2","-size","1280x800","-forcedpi","96","-data-dir",$dataDir `
    -RedirectStandardOutput (Join-Path $work "app.out.log") -RedirectStandardError (Join-Path $work "app.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
$app.Refresh()
Log ("hwnd={0} pid={1} apitab=2(body preset)" -f $hwnd, $app.Id)
Start-Sleep -Milliseconds 1000
Shot "g3440-01-startup" $hwnd

# URL 条：END+退格清空 → 中文组合提交。
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
VKey $hwnd 0x23
for ($i = 0; $i -lt 60; $i++) { Char $hwnd 0x08 }
$url = "https://t.example/中文路径/查询"
foreach ($c in $url.ToCharArray()) { Char $hwnd $c }
Log ("URL composed CJK ({0} chars)" -f $url.Length)
Shot "g3440-02-url-cjk" $hwnd

# 正文：点击请求体编辑区 → 中文多行。
ClickClient $hwnd 406 113
Start-Sleep -Milliseconds 400
Log "body tab clicked"
ClickClient $hwnd 500 260
Start-Sleep -Milliseconds 300
$body1 = "{`"名称`": `"中文值`""
foreach ($c in $body1.ToCharArray()) { Char $hwnd $c }
Char $hwnd 13
$body2 = "  `"备注`": `"第二行中文`" }"
foreach ($c in $body2.ToCharArray()) { Char $hwnd $c }
Log "body composed CJK multiline via WM_CHAR"
Shot "g3440-03-body-cjk" $hwnd

# Esc：取消组合/编辑态（归属记录）。
VKey $hwnd 0x1B
Log "VK_ESCAPE posted (cancel path)"
Start-Sleep -Milliseconds 500
Shot "g3440-04-after-esc" $hwnd

if ($app.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32I]::PostMessageW($app.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
$app.Refresh()
Log ("app exited={0} exitcode={1}" -f $app.HasExited, $(if ($app.HasExited) { $app.ExitCode } else { "TIMEOUT" }))
Log "PHASE-G3440 COMPLETE"
Write-Host "DRIVER COMPLETE"
