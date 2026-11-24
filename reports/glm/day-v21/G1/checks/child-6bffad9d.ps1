Add-Type -AssemblyName System.Windows.Forms
$f = New-Object System.Windows.Forms.Form
$f.Text = '下载文件 day21-g1'
$f.Show()
[System.Windows.Forms.Application]::DoEvents()
Set-Content -Path 'D:\Codes\DevOpsTool\.cache\day-v21\g1-evidence\ready-B' -Value 'ready' -Encoding ASCII
$d = (Get-Date).AddSeconds(60)
while ((Get-Date) -lt $d -and -not (Test-Path 'D:\Codes\DevOpsTool\.cache\day-v21\g1-evidence\release-B')) { [System.Windows.Forms.Application]::DoEvents(); Start-Sleep -Milliseconds 100 }
$f.Close()
