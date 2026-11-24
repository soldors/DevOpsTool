# D6 · Win10 candidate offline acceptance — tester checklist

Purpose: hand the same candidate to an independent **Windows 10** target machine and record TARGET-level
acceptance. Run everything from this folder on the Win10 box; keep build-machine results as LOCAL.

## Files
- `candidate-acceptance.ps1` (runner) — one command, emits OS/build/arch/DPI, candidate PE arch +
  SHA256 + size, launch exit code, smoke result, and a JSON record.
- Candidate binary (copy `opstool-day-x64.exe` next to this folder before running on target).

## Steps (on the Win10 target)
1. Copy `OpsTool` candidate exe into a clean folder (e.g. `%USERPROFILE%\OpsTest\`).
2. `certutil -hashfile OpsTool-day-x64.exe SHA256` → record; compare with build-machine LOCAL hash.
3. `pwsh -File candidate-acceptance.ps1 -Exe .\OpsTool-day-x64.exe -OutDir .\evidence` → expect exit 0 / PASS.
4. Manual UI pass (record screenshots):
   - Launch: first frame visible; top bar / module tabs / SQL editor / result pane render.
   - Switch module SQL→API→assets and back; SQL editor reloads.
   - Run a Demo query (offline); result grid shows; switch result/message/history tabs.
   - Toggle theme light/dark.
   - Close window; relaunch from same folder → same first page.
5. `Get-ComputerInfo | Select WindowsProductName,WindowsVersion,OsBuildNumber` for OS record.
6. Fill the结果 table below.

## Result table (tester fills; one row per target machine)
| Machine | Win build | Arch | DPI | Candidate SHA256 | Runner exit | First frame | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (Win10 target) | | | | | | | |

> Evidence levels: build-machine run = **LOCAL**; a passing run **on the Win10 target** = **TARGET**.
> A WO 7/WOW64 or odd-font environment should be recorded separately, not merged.
