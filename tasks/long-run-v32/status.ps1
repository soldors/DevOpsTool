param(
    [ValidateSet('GLM', 'DeepSeek')][string]$Agent = 'GLM',
    [string]$Package,
    [string]$WorktreesRoot,
    [switch]$RequireCheckpoint,
    [switch]$RequireComplete
)

$ErrorActionPreference = 'Stop'
$validator = Join-Path (Split-Path -Parent $PSScriptRoot) 'long-run-v31/status.py'
$arguments = @($validator, '--queue-dir', $PSScriptRoot, '--version', 'v32', '--agent', $Agent)
if ($Package) { $arguments += '--package', $Package }
if ($WorktreesRoot) { $arguments += '--worktrees-root', $WorktreesRoot }
if ($RequireCheckpoint) { $arguments += '--require-checkpoint' }
if ($RequireComplete) { $arguments += '--require-complete' }

& python @arguments
exit $LASTEXITCODE
