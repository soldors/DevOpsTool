# v33 G33-02 · G3653/G3655 LOCAL：API 诊断面板与运行态切换截图（-apipreset 预置口径）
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
public class W33P {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W33P]::SetProcessDPIAware()
$log = Join-Path $Evidence "G3653-3655-real-api-preset-shots.log"
Set-Content -Path $log -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $log -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W33P]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W33P+RECT
        [void][W33P]::GetWindowRect($hwnd, [ref]$r)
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
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) {
    $d = (Get-Date).AddSeconds($s)
    while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }
    return [IntPtr]::Zero
}
function Close-App([System.Diagnostics.Process]$p, [string]$label) {
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W33P]::PostMessageW($p.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log ("{0}: exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_presetwork"
if (Test-Path $work) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $work | Out-Null
$dataDir = Join-Path $work "datadir"
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
# 预置：err / 404 / timeout 三种诊断态
foreach ($preset in @("err","404","timeout")) {
    $app = Start-Process -FilePath $Exe -ArgumentList "-live","-module","api","-apipreset",$preset,"-size","1280x800","-forcedpi","96","-data-dir",$dataDir `
        -RedirectStandardOutput (Join-Path $work "p-$preset.out.log") -RedirectStandardError (Join-Path $work "p-$preset.err.log") -PassThru
    $h = Wait-Window $app 20
    if ($h -ne [IntPtr]::Zero) {
        $app.Refresh()
        Log ("preset {0}: hwnd={1} pid={2}" -f $preset, $h, $app.Id)
        Start-Sleep -Milliseconds 1000
        Shot ("g3653-$preset") $h
    } else { Log "preset ${preset}: FAIL window absent" }
    Close-App $app "preset-$preset"
}
Log "PHASE-G3653/G3655 COMPLETE"
Write-Host "DRIVER COMPLETE"
