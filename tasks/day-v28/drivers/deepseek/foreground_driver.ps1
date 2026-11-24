# foreground_driver.ps1 · day-v28 D19 · 前台驱动归属校验 + 安全退出
#
# 目标：给定候选窗口(class/title)+期望 PID/owner，校验归属；归属匹配且可操作才返回 GO（并记录将要
# 执行的输入动作数），否则拒绝(REFUSE 原因)，全程不做任何输入、不操作/不终止其它应用。供 D5 前台
# 另存为驱动在做任何前台动作前先行调用。
#
# 参数：
#   -Class <string>     目标窗口类名(空=不校验)
#   -Title <string>     目标窗口标题(空=不校验；含匹配)
#   -Pid   <int>        期望进程 PID(<=0=不校验)
#   -TimeoutMs <int>    等待窗口出现/可操作的超时(默认 3000)
#   -RequireVisible     要求 IsWindowVisible
# 输出：首行 LASTLINE 结果 GO|REFUSE，附 reason=... actions=0/1 ...；退出码 0=GO，非0=REFUSE/超时。
# 安全：任何 REFUSE/GONE/TIMEOUT 分支 actions=0，绝不调用 SetForegroundWindow/点击/发送键/结束进程。

param(
  [string]$Class = "",
  [string]$Title = "",
  [int]$TargetPid = 0,
  [int]$TimeoutMs = 3000,
  [switch]$RequireVisible
)

Add-Type @"
using System; using System.Text; using System.Runtime.InteropServices;
public static class W {
  public delegate bool EP(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(EP cb, IntPtr l);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint p);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern IntPtr GetWindow(IntPtr h, uint cmd);
  [DllImport("user32.dll")] public static extern bool IsWindow(IntPtr h);
  public static IntPtr Find(string cls, string title, out string foundCls, out string foundTitle, out uint pid) {
    IntPtr result = IntPtr.Zero; string rc="", rt=""; uint rp=0;
    EnumWindows((h,l)=>{
      if(!IsWindow(h)) return true;
      var sb=new StringBuilder(256); GetClassName(h,sb,256); string c=sb.ToString();
      var tb=new StringBuilder(512); GetWindowText(h,tb,512); string t=tb.ToString();
      bool ok=true;
      if(cls!="" && c!=cls) ok=false;
      if(title!="" && t.IndexOf(title,StringComparison.OrdinalIgnoreCase)<0) ok=false;
      if(ok){ uint p; GetWindowThreadProcessId(h,out p); result=h; rc=c; rt=t; rp=p; return false; }
      return true;
    }, IntPtr.Zero);
    foundCls=rc; foundTitle=rt; pid=rp; return result;
  }
}
"@

$deadline = [DateTime]::UtcNow.AddMilliseconds($TimeoutMs)
$hwnd = [IntPtr]::Zero
$fc = ""; $ft = ""; [uint32]$fp = 0
while ([DateTime]::UtcNow -lt $deadline) {
  $hwnd = [W]::Find($Class, $Title, [ref]$fc, [ref]$ft, [ref]$fp)
  if ($hwnd -ne [IntPtr]::Zero) { break }
  Start-Sleep -Milliseconds 100
}

function Refuse($reason) {
  Write-Output ("LASTLINE REFUSE reason=$reason actions=0")
  exit 2
}

if ($hwnd -eq [IntPtr]::Zero) { Refuse "gone(timeout: no matching window)" }
if (-not [W]::IsWindow($hwnd)) { Refuse "gone(not a window)" }
if ($TargetPid -gt 0 -and [int]$fp -ne $Pid) { Refuse ("pid_mismatch found=$fp want=$Pid") }
if ($RequireVisible -and -not [W]::IsWindowVisible($hwnd)) { Refuse "not_visible" }
if (-not [W]::IsWindowEnabled($hwnd)) { Refuse "not_enabled(unoperable)" }

# 归属校验通过：记录可执行的前台输入动作计数(由调用方执行实际输入)。此处不执行任何输入。
Write-Output ("LASTLINE GO hwnd=0x{0:X} pid={1} class='{2}' title='{3}' actions=0 verify=ok" -f [int64]$hwnd, $fp, $fc, $ft)
exit 0

