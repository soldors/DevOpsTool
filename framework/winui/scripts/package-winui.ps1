# Build a local candidate from the committed module, never from untracked files.
[CmdletBinding(DefaultParameterSetName='Build')]
param(
    [Parameter(Mandatory,ParameterSetName='Build')][string]$OutDir,
    [Parameter(Mandatory,ParameterSetName='Build')][string]$Win7GoExe,
    [Parameter(Mandatory,ParameterSetName='Verify')][string]$Archive,
    [Parameter(Mandatory,ParameterSetName='Verify')][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$ExpectedSHA256
)
$ErrorActionPreference = 'Stop'
# Shared candidate source and evidence checks. This file is embedded by the
# P40 patch into the authorized production scripts; it is not a third script.
# Shared candidate source and evidence checks. This file is embedded by the
# P40 patch into the authorized production scripts; it is not a third script.
function Resolve-WinUISource([string]$Directory) {
    $mod = (Resolve-Path -LiteralPath $Directory -ErrorAction Stop).Path
    if (!(Test-Path -LiteralPath (Join-Path $mod 'go.mod') -PathType Leaf)) { throw 'WinUI module has no go.mod.' }
    # Windows PowerShell 5.1 passes native argv as ANSI. Use a native-safe
    # working directory for Git -C when the path contains Unicode characters.
    if ($PSVersionTable -and $PSVersionTable.PSVersion -and $PSVersionTable.PSVersion.Major -lt 6) {
        $console = $mod.Replace('\','/')
        if ($console -match '[^\x00-\x7f]') {
            $console = (New-Object -ComObject Scripting.FileSystemObject).GetFolder($mod).ShortPath.Replace('\','/')
        }
        if ($console -and $console -match '^[\x00-\x7f]+$') { $mod = $console }
    }
    $ErrorActionPreference = 'Continue'
    $dirty = (& git -C $mod status --porcelain -- . 2>&1 | Out-String).Trim()
    $statusCode = $LASTEXITCODE
    $repo = (& git -C $mod rev-parse --show-toplevel 2>&1 | Out-String).Trim()
    $topCode = $LASTEXITCODE
    $rev = (& git -C $mod rev-parse --verify HEAD 2>&1 | Out-String).Trim()
    $revCode = $LASTEXITCODE
    $prefix = (& git -C $mod rev-parse --show-prefix 2>&1 | Out-String).Trim()
    $prefixCode = $LASTEXITCODE
    $ErrorActionPreference = 'Stop'
    if ($statusCode -ne 0 -or $dirty) { throw 'WinUI module is dirty; a clean committed checkout is required.' }
    if ($topCode -ne 0 -or !$repo) { throw 'Cannot resolve Git root.' }
    if ($revCode -ne 0 -or $rev -notmatch '^[0-9a-fA-F]{40}$') { throw 'No committed source.' }
    if ($prefixCode -ne 0) { throw 'Cannot resolve module prefix.' }
    $prefix = $prefix.Replace('\','/').Trim('/')
    $tree = if ($prefix) { (& git -C $repo rev-parse --verify ($rev + ':' + $prefix) 2>&1 | Out-String).Trim() } else { (& git -C $repo rev-parse --verify ($rev + '^{tree}') 2>&1 | Out-String).Trim() }
    if ($LASTEXITCODE -ne 0 -or $tree -notmatch '^[0-9a-fA-F]{40}$') { throw 'Cannot resolve module tree.' }
    $layout = if ($prefix) { 'nested-module' } else { 'standalone-root' }
    $scope = $rev + $(if ($prefix) { ':' + $prefix } else { '^{tree}' })
    return [ordered]@{ module = (Resolve-Path -LiteralPath $Directory -ErrorAction Stop).Path; repo = $repo; prefix = $prefix; module_layout = $layout; layout = $layout; commit = $rev; tree = $tree; scope = $scope }
}
function New-WinUISourceArchive([object]$Source, [string]$Zip) {
    if (Test-Path -LiteralPath $Zip) { throw 'Refuse to replace an existing source archive.' }
    & git -C $Source['repo'] archive --format=zip --prefix=winui/ "--output=$Zip" $Source['tree']
    if ($LASTEXITCODE -or !(Test-Path -LiteralPath $Zip -PathType Leaf)) { throw 'git archive failed.' }
}
function Get-WinUISourceManifest([object]$Source) {
    $ErrorActionPreference = 'Continue'
    $raw = (& git -C $Source['repo'] ls-tree -r $Source['scope'] 2>&1 | Out-String).Split("`n")
    if ($LASTEXITCODE -ne 0 -or !$raw.Count) { throw 'git ls-tree failed.' }
    $box = New-Object System.Collections.ArrayList
    $manifest = @{}
    foreach ($part in @($raw)) {
        $entry = [string]$part
        if ([string]::IsNullOrWhiteSpace($entry)) { continue }
        $tab = $entry.IndexOf("`t")
        if ($tab -lt 1) { throw 'Unexpected ls-tree record.' }
        $meta = $entry.Substring(0, $tab) -split ' '
        if ($meta.Count -ne 3 -or $meta[1] -cne 'blob' -or $meta[2] -notmatch '^[0-9a-f]{40,64}$') { throw "Unsupported Git entry: $entry" }
        $path = $entry.Substring($tab + 1).Replace('\','/').TrimEnd("`r").TrimStart('/')
        # The tree-ish is the Git module tree, whose result is already module-relative.
        $path = 'winui/' + $path
        $manifest[$path] = $meta[2]
    }
    [void]$box.Add($manifest)
    return $box
}
function Assert-WinUISourceArchive([object]$Source, [string]$Zip, [object]$Digest, [string]$Unpacked) {
    if (!(Test-Path -LiteralPath $Unpacked -PathType Container)) { throw 'Trusted unpack is missing.' }
    $digestExpected = if ($Digest -is [string]) { $Digest } else { [string]$Digest.Expected }
    $actual = (Get-FileHash -LiteralPath $Zip -Algorithm SHA256).Hash.ToUpperInvariant()
    if (!$digestExpected -or $actual -cne $digestExpected.ToUpperInvariant()) { throw "SHA256 mismatch: got $actual" }
    $archive = @{}
    $files = 0
    $prefixLen = $Unpacked.TrimEnd('\').Length + 1
    if (!(Test-Path -LiteralPath $Unpacked -PathType Container)) { throw 'Trusted unpack is missing.' }
    foreach ($item in @(Get-ChildItem -LiteralPath $Unpacked -Force -Recurse)) {
        if ($item.PSIsContainer) { continue }
        $rel = 'winui/' + $item.FullName.Substring($prefixLen).Replace('\','/')
        $archive[$rel] = $item
        $files++
    }
    $sourceHashes = Get-CandidateMember $Source 'manifest'
    if ($sourceHashes -is [System.Collections.IList]) {
        if ($sourceHashes.Count -ne 1) { throw 'Invalid source manifest container.' }
        $sourceHashes = $sourceHashes[0]
    }
    if (!($sourceHashes -is [System.Collections.IDictionary]) -or !$sourceHashes.Count) { throw 'Missing pinned source manifest.' }
    $want = @($sourceHashes.Keys | ForEach-Object { [string]$_ } | Sort-Object)
    $got = @($archive.Keys | Sort-Object)
    if ($files -ne $archive.Count -or ($want -join "`n") -cne ($got -join "`n")) {
        throw 'Archive file set differs from the committed WinUI module tree.'
    }
    foreach ($path in $want) {
        if ($archive[$path].Length -gt 0 -and $path -notmatch '\.(png|ico|zip|exe|dll)$') {
            # Git's object ID covers the raw archive bytes.
            $archiveFile = [string]$archive[$path].FullName
            $archiveHash = [string](& git -C ([string]$Source['repo']) hash-object -t blob $archiveFile)
            if ($LASTEXITCODE -ne 0 -or $archiveHash.Length -ne 40) { throw "Cannot inspect trusted archive file: $path" }
            if ($archiveHash -cne ([string]$sourceHashes[$path]).Trim()) { throw "Archive differs from committed source: $path" }
            $live = Join-Path ([string]$Source['module']) ($path.Replace('/','\'))
            if (Test-Path -LiteralPath $live -PathType Leaf) {
                $normalized = [string](& git -C ([string]$Source['repo']) hash-object ("--path=" + [string]$Source['prefix'] + $path) $live)
                if ($LASTEXITCODE -ne 0) { throw "Cannot inspect working source: $path" }
                if ($normalized.Trim() -cne ([string]$sourceHashes[$path]).Trim()) { throw "Working source is dirty: $path" }
            }        }
    }
    return [ordered]@{ archive_source_matches=$true; archive_entries=$files; archive_sha256=$actual; module_tree=$Source['tree']; source_commit=$Source['commit'] }
}

function Get-GitBlobID([string]$Path) {
    $bytes = [IO.File]::ReadAllBytes($Path)
    $header = [Text.Encoding]::ASCII.GetBytes(('blob ' + $bytes.Length.ToString([Globalization.CultureInfo]::InvariantCulture) + [char]0))
    $sha = [Security.Cryptography.SHA1]::Create()
    try {
        [void]$sha.TransformBlock($header,0,$header.Length,$header,0)
        [void]$sha.TransformFinalBlock($bytes,0,$bytes.Length)
        return ([BitConverter]::ToString($sha.Hash)).Replace('-','').ToLowerInvariant()
    } finally { $sha.Dispose() }
}
function Get-CandidateMember([object]$Data, [string]$Name) {
    if ($null -eq $Data) { return $null }
    if ($Data -is [System.Collections.IDictionary]) {
        foreach ($key in @($Data.Keys)) { if ([string]$key -ceq $Name) { return $Data[$key] } }
        return $null
    }
    $prop = $Data.PSObject.Properties[$Name]
    if ($null -ne $prop) { return $prop.Value }
    return $null
}
function Test-CandidateMember([object]$Data, [string]$Name) {
    if ($Data -is [System.Collections.IDictionary]) {
        foreach ($key in @($Data.Keys)) { if ([string]$key -ceq $Name) { return $true } }
        return $false
    }
    return ($null -ne $Data) -and ($null -ne $Data.PSObject.Properties[$Name])
}
function Get-CandidateKeys([object]$Data) {
    if ($null -eq $Data) { return @() }
    if ($Data -is [System.Collections.IDictionary]) { return @($Data.Keys | ForEach-Object { [string]$_ }) }
    if ($Data -is [string] -or $Data -is [ValueType]) { return @() }
    return @($Data.PSObject.Properties | ForEach-Object { $_.Name })
}
function Assert-CandidateKeys([object]$Data, [string[]]$Allowed, [string]$Context) {
    foreach ($key in @(Get-CandidateKeys $Data)) {
        if ($Allowed -cnotcontains $key) { throw "$Context has unexpected member '$key'." }
    }
}
function Test-CandidateValue([object]$Actual, [string]$Expected) {
    return ($Actual -is [string]) -and ($Actual -ceq $Expected)
}
function Test-CandidateBool([object]$Actual) {
    return ($Actual -is [bool])
}
function Read-CandidateJSON([string]$Path, [string]$Label) {
    if (!(Test-Path -LiteralPath $Path -PathType Leaf)) { throw "$Label missing: $Path" }
    $info = Get-Item -LiteralPath $Path
    if ($info.Length -gt 8MB) { throw "$Label is too large." }
    try { $data = [IO.File]::ReadAllText($Path, [Text.Encoding]::UTF8) | ConvertFrom-Json -ErrorAction Stop }
    catch { throw "$Label is not valid JSON: $($_.Exception.Message)" }
    if ($null -eq $data -or $data -is [string] -or $data -is [Array] -or $data -is [ValueType]) { throw "$Label must be a JSON object." }
    return $data
}

function Assert-WinUIHash([string]$Path, [string]$Expected) {
    if (!(Test-Path -LiteralPath $Path -PathType Leaf) -or (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -ine $Expected) { throw 'WinUI SHA256 mismatch.' }
}
if ($PSCmdlet.ParameterSetName -eq 'Verify') {
    Assert-WinUIHash $Archive $ExpectedSHA256
    'SHA256 MATCH'
    return
}
$Sdk = (Get-Command -Name $Win7GoExe -CommandType Application -ErrorAction Stop).Source
$source = Split-Path -Parent $PSScriptRoot
$dest = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutDir)
if ([string]::IsNullOrWhiteSpace($OutDir) -or
    (($dest.TrimEnd('\') + '\').StartsWith(($source.TrimEnd('\') + '\'), [StringComparison]::OrdinalIgnoreCase))) {
    throw 'Choose an output directory outside the module.'
}
if ((Test-Path -LiteralPath $dest -PathType Leaf) -or ((Test-Path -LiteralPath $dest -PathType Container) -and [IO.Directory]::GetFileSystemEntries($dest).Length -gt 0)) {
    throw 'Candidate already exists. Choose a new empty output directory.'
}
$oldProxy = $env:GOPROXY
$oldWork = $env:GOWORK
$oldCgo = $env:CGO_ENABLED
$oldGoToolchain = $env:GOTOOLCHAIN
Push-Location -LiteralPath $source
try {
    # Both sibling layouts resolve through the Git module prefix.
    $srcInfo = Resolve-WinUISource $source
    $srcInfo.manifest = Get-WinUISourceManifest $srcInfo
    $rev = $srcInfo.commit
    $tree = $srcInfo.tree
    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $name = "winui-source-$($rev.Substring(0,12)).zip"
    $final = Join-Path $dest $name
    if ((Test-Path -LiteralPath $final) -or (Test-Path -LiteralPath "$final.sha256")) {
        throw 'Candidate already exists. Choose another output directory.'
    }
    $work = Join-Path $dest ('.check-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work | Out-Null
    $zip = Join-Path $work $name
    # $tree identifies the module even when it is nested in a larger repo.
    New-WinUISourceArchive $srcInfo $zip
    $sha = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash
    Expand-Archive -LiteralPath $zip -DestinationPath $work
    $module = Join-Path $work 'winui'
    if (!(Select-String -Quiet -LiteralPath (Join-Path $module 'go.mod') -Pattern '^module github\.com/soldors/winui$')) {
        throw 'Unexpected module.'
    }
    $srcInfo.module = $module
    $proof = Assert-WinUISourceArchive $srcInfo $zip $sha $module
    # Use the archived gate to test the unpacked candidate offline.
    $env:GOPROXY = 'off'
    $env:GOWORK = 'off'
    $env:CGO_ENABLED = '0'
    $env:GOTOOLCHAIN = 'local'
    $check = Join-Path $module 'scripts\test-winui.ps1'
    if (!(Test-Path -LiteralPath $check -PathType Leaf)) { throw 'Packaged module is missing scripts/test-winui.ps1.' }
    & $check
    if ($LASTEXITCODE) { throw 'Standard SDK failed.' }
    & $check -Win7 -GoExe $Sdk
    if ($LASTEXITCODE) { throw 'Windows 7 SDK failed.' }
    # Validation ran only on the extracted archive; publish the verified zip once.
    [IO.File]::Copy($zip, $final, $false)
    Assert-WinUIHash $final $sha
    $sum = Join-Path $work "$name.sha256"
    [IO.File]::WriteAllText($sum, "$sha  $name" + [Environment]::NewLine, [Text.Encoding]::ASCII)
    [IO.File]::Copy($sum, "$final.sha256", $false)
    "REVISION=$rev"
    "SOURCE=$final"
    "SHA256=$sha"
    "VERIFIED_TREE=$module"
}
finally {
    $env:GOPROXY = $oldProxy
    $env:GOWORK = $oldWork
    $env:CGO_ENABLED = $oldCgo
    $env:GOTOOLCHAIN = $oldGoToolchain
    Pop-Location
}
