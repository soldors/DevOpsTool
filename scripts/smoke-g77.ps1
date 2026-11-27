# G77-G79 产物冒烟：启动 x64 产物，确认存活与主窗口，6 秒后退出。
$exe = 'D:\Codes\DevOpsTool\.cache\core-glm-backend\glm\dist\OpsTool-Demo-x64.exe'
$p = Start-Process -FilePath $exe -PassThru
Start-Sleep -Seconds 6
$exitCode = 'n/a'
if ($p.HasExited) { $exitCode = $p.ExitCode }
$alive = -not $p.HasExited
$hwnd = 0
if ($alive) { $hwnd = (Get-Process -Id $p.Id).MainWindowHandle }
Write-Output ("ALIVE={0} PID={1} HWND={2} EXITCODE={3}" -f $alive, $p.Id, $hwnd, $exitCode)
if ($alive -and $hwnd -ne 0) {
    Stop-Process -Id $p.Id -Force
    Write-Output 'SMOKE_OK alive-with-window'
} elseif ($alive) {
    Stop-Process -Id $p.Id -Force
    Write-Output 'SMOKE_WARN alive-no-window'
} else {
    Write-Output 'SMOKE_FAIL exited-early'
}
