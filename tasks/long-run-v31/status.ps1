param(
    [ValidateSet('Core', 'DeepSeek', 'GLM')][string]$Agent,
    [string]$Package,
    [string]$WorktreesRoot,
    [switch]$RequireCheckpoint,
    [switch]$RequireComplete
)

$ErrorActionPreference = 'Stop'
$arguments = @(Join-Path $PSScriptRoot 'status.py')
if ($Agent) { $arguments += '--agent', $Agent }
if ($Package) { $arguments += '--package', $Package }
if ($WorktreesRoot) { $arguments += '--worktrees-root', $WorktreesRoot }
if ($RequireCheckpoint) { $arguments += '--require-checkpoint' }
if ($RequireComplete) { $arguments += '--require-complete' }

& python @arguments
exit $LASTEXITCODE
