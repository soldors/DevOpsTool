# Run the UI suite from the project root. TestMain enforces isolation even
# when the user, IDE or build scripts invoke go test directly.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$oldCgo = $env:CGO_ENABLED
$oldClipboard = $env:OPSTOOL_TEST_SYSTEM_CLIPBOARD
$goArgs = @($args)
if ($goArgs.Count -ge 2 -and $goArgs[0] -eq 'go' -and $goArgs[1] -eq 'test') {
    $goArgs = @($goArgs | Select-Object -Skip 2)
}
if ($goArgs.Count -eq 0) { $goArgs = @('./cmd/opstool') }
$native = $goArgs[0] -eq '-NativeClipboard'
if ($native) {
    if ($goArgs.Count -ne 1) { throw 'Use -NativeClipboard alone.' }
    $goArgs = @('-run', '^(TestUIIsolation|TestV17ClipboardRoundTrip|TestClipboardBusyWorkerDoesNotBlockUI|TestD4SetClipboardSynthetic|TestD4CopyResultRowWritesClipboard)$', './cmd/opstool')
}
if ($goArgs -match '\.go$|^-exec(=|$)') {
    throw 'Run the package tests with their TestMain, without individual files or a custom runner.'
}
if (!($goArgs -match '^(\.|\.{1,2}[\\/]|opstool[\\/])')) {
    $goArgs += './cmd/opstool'
}
Push-Location -LiteralPath $root
try {
    $env:CGO_ENABLED = '0'
    $env:OPSTOOL_TEST_SYSTEM_CLIPBOARD = if ($native) { '1' } else { $null }
    & go test -v -count=1 @goArgs
    $code = $LASTEXITCODE
}
finally {
    $env:CGO_ENABLED = $oldCgo
    $env:OPSTOOL_TEST_SYSTEM_CLIPBOARD = $oldClipboard
    Pop-Location
}
exit $code
