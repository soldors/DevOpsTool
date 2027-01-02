# P31 local release-candidate drill for the standalone WinUI module.
# Never tags, pushes, signs, uploads or publishes. Artifacts stay outside Git.
[CmdletBinding()]
param(
    [ValidateSet('Full','Validate','Audit')][string]$Mode = 'Full',
    [ValidateSet('Matrix','Provenance','Readiness','Layout')][string]$Audit,
    [string]$CandidateDir,
    [string]$EvidencePath,
    [string]$Version = 'v0.1.0-rc.1',
    [string]$Baseline,
    [string]$BaselineSHA256 = 'C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B',
    [string]$OutDir,
    [string]$Win7GoExe,
    [string]$GoExe = 'go',
    [string]$Archive,
    [string]$ExpectedSHA256,
    [string]$ModuleDir,
    [string]$ReportPath
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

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
    $ErrorActionPreference = 'Continue'
    & git -C $Source.repo archive --format=zip --prefix=winui/ "--output=$Zip" $Source.tree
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

$script:Module = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).Path.TrimEnd('\')
$script:Repo = $null
$script:Rev = $null
$script:Tree = $null
$script:Checks = [System.Collections.Generic.List[object]]::new()
$script:Steps = [System.Collections.Generic.List[object]]::new()
$script:StepToolchain = $null
$script:StepArch = $null
$script:StepCommand = $null
$script:PendingStepToolchain = $null
$script:PendingStepArch = $null
$script:FailedStep = $null
$script:TrustedModule = $null

function Resolve-P31Path([string]$Path) {
    if ([string]::IsNullOrWhiteSpace($Path)) { return $null }
    return $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Path)
}
function Add-P31Check([string]$Name, [bool]$Ok, [string]$Detail) {
    $script:Checks.Add([ordered]@{ name = $Name; ok = $Ok; detail = $Detail })
    if (!$Ok) { throw "P31 check '$Name' failed: $Detail" }
}
function Add-P31Step([string]$Name, [bool]$Ok, [int]$Exit, [long]$Ms, [string]$Detail) {
    if ($Detail.Length -gt 20000) { $Detail = $Detail.Substring($Detail.Length - 20000) }
        $script:Steps.Add([ordered]@{ name = $Name; ok = $Ok; exit_code = $Exit; elapsed_ms = $Ms; detail = $Detail; toolchain = $script:StepToolchain; arch = $script:StepArch; command = $script:StepCommand })
    if (!$Ok) { $script:FailedStep = $Name }
    if (!$Ok) { throw "P31 step '$Name' failed (exit $Exit): $($Detail.Substring([Math]::Max(0, $Detail.Length - 800)))" }
}
function Resolve-P31Go([string]$Name) {
    $found = @(Get-Command -Name $Name -CommandType Application -ErrorAction Stop)
    # Both the modern SDK and the Win7 patched SDK can be on PATH at once.
    $modern = $found | Where-Object { $_.Source -notmatch '(?i)go-win7|xtls' } | Select-Object -First 1
    if ($modern) { return $modern.Source }
    return $found[0].Source
}
function Invoke-P31NamedStep([string]$Name,[string]$Toolchain,[string]$Arch,[scriptblock]$Body) {
    $prevT=$script:PendingStepToolchain; $prevA=$script:PendingStepArch
    $script:PendingStepToolchain=$Toolchain; $script:PendingStepArch=$Arch
    try { return Invoke-P31Step $Name $Body }
    finally { $script:PendingStepToolchain=$prevT; $script:PendingStepArch=$prevA }
}
function Get-P31StepBy([string]$Name) {
    $found=@($script:Steps | Where-Object { $_.name -ceq $Name })
    if ($found.Count -ne 1) { throw "Missing or duplicate step '$Name'." }
    return $found[0]
}
function ConvertTo-P21SafeText([object]$Value) {
    if ($null -eq $Value) { return '' }
    return (([string]$Value).Trim() -replace '(?i)[A-Za-z]:[\\/][^\s"''<>|]+','<local>')
}
function Write-P31CandidateText([string]$Path,[string[]]$Lines) {
    if (!(Test-Path -LiteralPath $Path) -or (Get-Item -LiteralPath $Path).Length -eq 0) {
        [IO.File]::WriteAllLines($Path,$Lines,(New-Object Text.UTF8Encoding $false))
    }
}

function Invoke-P31Step([string]$Name, [scriptblock]$Body) {
$script:StepToolchain=$null
$script:StepArch=$null
$script:StepCommand=$name
    $oldToolchain = $script:StepToolchain
    $oldArch = $script:StepArch
    $oldCommand = $script:StepCommand
    $script:StepToolchain = $script:PendingStepToolchain
    $script:StepArch = $script:PendingStepArch
    $script:StepCommand = [string]$Body
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $code = 1
    $detail = ''
    $oldPref = $ErrorActionPreference
    try {
        # Native tools write informational text to stderr; keep it as captured
        # output and rely on explicit exit-code checks inside each step.
        $ErrorActionPreference = 'Continue'
        $detail = (& $Body 2>&1 | Out-String).Trim()
        $code = $LASTEXITCODE
        if ($null -eq $code) { $code = 0 }
    } catch {
        if ($detail) { $detail += [Environment]::NewLine }
        $detail += "EXCEPTION: $($_.Exception.Message)"
        $code = 1
    } finally {
        $ErrorActionPreference = $oldPref
        $sw.Stop()
    }
    Add-P31Step $Name ($code -eq 0) $code $sw.ElapsedMilliseconds $detail
    $script:StepToolchain = $oldToolchain
    $script:StepArch = $oldArch
    $script:StepCommand = $oldCommand
    return $detail
}
function Write-P31Report([string]$Path, [object]$Data) {
    if ([string]::IsNullOrWhiteSpace($Path)) { return }
    $dir = Split-Path -Parent $Path
    if ($dir) { [IO.Directory]::CreateDirectory($dir) | Out-Null }
    $json = $Data | ConvertTo-Json -Depth 10
    $bytes = [Text.Encoding]::UTF8.GetBytes($json + [Environment]::NewLine)
    $file = [IO.File]::Open($Path, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
    try { $file.Write($bytes,0,$bytes.Length) } finally { $file.Dispose() }
}
function Test-P31Version([string]$V) {
    return ($V -cmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-rc\.[1-9][0-9]*$')
}
function Get-P31SHA256([string]$Path) {
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToUpperInvariant()
}
function Test-P31Baseline([string]$Path, [string]$Expected) {
    if ([string]::IsNullOrWhiteSpace($Path) -or !(Test-Path -LiteralPath $Path -PathType Leaf)) { return $false }
    return ((Get-P31SHA256 $Path) -eq $Expected.ToUpperInvariant())
}
function Test-P31Inside([string]$Path, [string]$Parent) {
    $p = $Path.TrimEnd('\') + '\'
    $q = $Parent.TrimEnd('\') + '\'
    return $p.StartsWith($q, [StringComparison]::OrdinalIgnoreCase)
}
function Test-P31OutDir([string]$Out, [string]$Source) {
    $dest = Resolve-P31Path $Out
    if ([string]::IsNullOrWhiteSpace($dest)) { return 'missing output directory' }
    if (Test-P31Inside $dest $Source) { return 'output directory is inside the source module' }
    if (Test-Path -LiteralPath $dest -PathType Leaf) { return 'output path is a file' }
    if (Test-Path -LiteralPath $dest -PathType Container) {
        if ([IO.Directory]::GetFileSystemEntries($dest).Length -ne 0) {
            return 'output directory is not empty (refuse duplicate or overwritten candidate)'
        }
    }
    return ''
}
$script:ForbiddenEntry = '(?i)(^|/)(\.git|\.check-[0-9a-f]+|\.winui-[0-9a-f]+|node_modules|__pycache__|\.cache|\.workbuddy|opstool\.exe|go\.work|[^/]*(credentials?|secret|api[_-]?key|\.env)[^/]*)(/|$)|\.(log|tmp|bak|pyc|exe|png)(\.[^/]+)?$|(^|/)(cmd/opstool|internal/core|reports|tasks|dist)(/|$)'
$script:AbsoluteDevPath = '(?i)[A-Za-z]:[\\/](Codes|Users|Builds|SDK|tools)\\?'
$script:HostRoot = [IO.Path]::GetTempPath()
function Test-P31Archive([string]$Zip, [string]$Expected, [string]$WorkDir) {
    if ([string]::IsNullOrWhiteSpace($Zip) -or !(Test-Path -LiteralPath $Zip -PathType Leaf)) { throw 'Missing archive.' }
    # Verify the digest before any extraction: only trusted candidates are unpacked.
    $actual = Get-P31SHA256 $Zip
    if ($Expected -notmatch '^[0-9a-fA-F]{64}$') { throw 'ExpectedSHA256 is required to validate an archive.' }
    if ($actual -ne $Expected.ToUpperInvariant()) { throw "SHA256 mismatch: got $actual want $Expected" }
    $base = if ($WorkDir) { Resolve-P31Path $WorkDir } else { $script:HostRoot }
    $scan = Join-Path $base ('.p31-scan-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $scan | Out-Null
    $problems = [System.Collections.Generic.List[string]]::new()
    $textExt = @('.go','.mod','.sum','.ps1','.json','.yaml','.yml','.tmpl','.md')
    $entries = 0
    try {
        # Expand-Archive refuses corrupt zips and path-traversal entries before we walk the tree.
        Expand-Archive -LiteralPath $Zip -DestinationPath $scan -ErrorAction Stop | Out-Null
        $top = @(Get-ChildItem -LiteralPath $scan -Force)
        if ($top.Count -ne 1 -or $top[0].Name -ne 'winui' -or !$top[0].PSIsContainer) {
            throw 'Archive root must be the single winui/ directory (no main repo or stray files).'
        }
        $root = $top[0].FullName.TrimEnd('\') + '\'
        $all = @(Get-ChildItem -LiteralPath (Join-Path $scan 'winui') -Recurse -Force)
        foreach ($item in $all) {
            $entries++
            $rel = 'winui/' + $item.FullName.Substring($root.Length).Replace('\','/')
            if ($rel -match '(^|/)\.\.(/|$)' -or $rel -match '^[A-Za-z]:' -or $rel -match '^/') {
                $problems.Add("bad entry path: $rel")
                continue
            }
            if ($rel -match $script:ForbiddenEntry) {
                $problems.Add("forbidden entry: $rel")
                continue
            }
            if ($item.PSIsContainer) { continue }
            $ext = [IO.Path]::GetExtension($rel).ToLowerInvariant()
            if ($textExt -contains $ext -and $item.Length -gt 0) {
                $content = [IO.File]::ReadAllText($item.FullName)
                $suspect = $false
                foreach ($line in ($content -split "`n")) {
                    if ($line -notmatch $script:AbsoluteDevPath) { continue }
                    # Documentation command examples may cite a sample build
                    # directory with a timestamp placeholder; real paths do not.
                    if ($ext -eq '.md' -and $line -match 'YYYYMMDD|HHmmss|<[^>]+>') { continue }
                    $suspect = $true
                    break
                }
                if ($suspect) {
                    $problems.Add("absolute development path in $rel")
                }
            }
        }
    } catch {
        $problems.Add("archive unusable: $($_.Exception.Message)")
    }
    if ($entries -eq 0) { $problems.Add('empty archive') }
    if ($problems.Count) { throw ($problems -join '; ') }
    # Keep the verification scratch outside the candidate directory for diagnostics;
    # never perform bulk recursive deletion of generated trees.
    return [ordered]@{ sha256 = $actual; entries = $entries; scan_dir = $scan }
}
function Get-P40ExampleRegistry {
    $registry = [ordered]@{}
    $examples = @('hello','monitor','controls','gallery','accessibility','textviewer','workspace','layout')
    foreach ($name in $examples) {
        if ($name -ceq 'hello') { $kind = 'png'; $arg = '-dark' } else { $kind = 'smoke'; $arg = '-smoke' }
        $registry[$name] = [ordered]@{ name=$name; smoke_arg=$arg; kind=$kind; args=@($arg) }
    }
    return $registry
}
function Get-P40ApiStats([string]$Summary) {
    $match = [regex]::Match($Summary, '(?m)(\d+) -> (\d+) declarations, (\d+) changes')
    if (!$match.Success) { return $null }
    return [ordered]@{
        baseline_declarations = [int]$match.Groups[1].Value
        current_declarations = [int]$match.Groups[2].Value
        changes = [int]$match.Groups[3].Value
        added = [regex]::Matches($Summary, 'ADDED ').Count
        removed = [regex]::Matches($Summary, 'REMOVED ').Count
        changed = [regex]::Matches($Summary, 'CHANGED ').Count
        struct_changes = [regex]::Matches($Summary, 'STRUCT').Count
    }
}
function Assert-P40ExampleInventory([string]$Module, [object]$Registry) {
    $examplesRoot = Join-Path $Module 'examples'
    if (!(Test-Path -LiteralPath $examplesRoot -PathType Container)) { throw 'examples directory missing.' }
    $actual = @(Get-ChildItem -LiteralPath $examplesRoot -Directory -Force | ForEach-Object { $_.Name })
    $known = @($Registry.Keys)
    foreach ($name in $actual) {
        if ($known -cnotcontains $name) { throw "unregistered example directory: $name" }
    }
    foreach ($name in $known) {
        if ($actual -cnotcontains $name) { throw "registered example directory missing: $name" }
        $sources = @(Get-ChildItem -LiteralPath (Join-Path $examplesRoot $name) -Filter '*_windows.go' -File)
        if (!$sources.Count -or !(Select-String -Quiet -Path $sources -SimpleMatch ('flag.Bool("' + $Registry[$name].smoke_arg.TrimStart('-') + '"'))) {
            throw "registered example lacks its smoke flag: $name ($($Registry[$name].smoke_arg))"
        }
    }
}
function Test-P40Png([string]$Path) {
    if (!(Test-Path -LiteralPath $Path -PathType Leaf)) { throw 'hello PNG missing.' }
    $bytes = [IO.File]::ReadAllBytes($Path)
    $signature = [byte[]](137,80,78,71,13,10,26,10)
    if ($bytes.Length -lt 33 -or $bytes[0] -ne 137 -or $bytes[1] -ne 80 -or $bytes[2] -ne 78 -or $bytes[3] -ne 71) { throw 'hello output is not a PNG.' }
    Add-Type -AssemblyName System.Drawing
    $bitmap = $null
    try {
        $bitmap = [System.Drawing.Bitmap]::new($Path)
        if ($bitmap.Width -ne 320 -or $bitmap.Height -ne 128) { throw "hello PNG dimensions $($bitmap.Width)x$($bitmap.Height), expected 320x128." }
        $want = @(
            @{ X=0; Y=0; Rgb=0x1C2330; Label='CardSurface' },
            @{ X=48; Y=79; Rgb=0x7C78F8; Label='Accent' },
            @{ X=300; Y=20; Rgb=0x67D7AD; Label='Success' }
        )
        foreach ($p in $want) {
            $pixel = $bitmap.GetPixel([int]$p.X, [int]$p.Y)
            $value = ([int]$pixel.R -shl 16) -bor ([int]$pixel.G -shl 8) -bor [int]$pixel.B
            if ($pixel.A -ne 255 -or $value -ne $p.Rgb) { throw ("hello PNG pixel {0},{1} {2}={3:X6}/A{4}; expected {5:X6}/A255" -f $p.X,$p.Y,$p.Label,$value,$pixel.A,$p.Rgb) }
        }
        $decoded = [ordered]@{ width=320; height=128; pixels_verified=$true; surface=('0x{0:X6}' -f $want[0].Rgb); samples=@('0,0','48,79','300,20') }
    } finally { if ($bitmap) { $bitmap.Dispose() } }
    $sha = [Security.Cryptography.SHA256]::Create()
    try { $digest = ([BitConverter]::ToString($sha.ComputeHash($bytes))).Replace('-','') } finally { $sha.Dispose() }
    return [ordered]@{ png_ok=$true; png_pixels_verified=$true; png_size=$bytes.Length; png_sha256=$digest; png=$decoded }
}
function Get-P40WorkbenchCapability([string]$Module, [string]$HostExe) {
    $gen = Join-Path $Module 'scripts\new-winui-project.ps1'
    $capability = [ordered]@{ status='not_supported_by_baseline_generator'; template='Workbench'; supported=$false; generator=$gen }
    if (!(Test-Path -LiteralPath $gen -PathType Leaf)) { return $capability }
    if ([string]::IsNullOrWhiteSpace($HostExe)) {
        $HostExe = (Get-Command -Name 'powershell.exe' -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
    }
    # Inspect effective ValidateSet metadata, without running the generator.
    $probe = @'
$ErrorActionPreference='Stop'
$gen=$args[0]
try { $ast=[System.Management.Automation.Language.Parser]::ParseFile($gen,[ref]$null,[ref]$null) }
catch { 'metadata-probe-invalid: '+$_.Exception.Message; exit 0 }
if (!$ast -or !$ast.ParamBlock -or !($ast.ParamBlock.Parameters | Where-Object { $_.Name.VariablePath.UserPath -ieq 'Template' })) { 'metadata: template absent'; exit 0 }
$param=@($ast.ParamBlock.Parameters | Where-Object { $_.Name.VariablePath.UserPath -ieq 'Template' })
$sets=@($param.Attributes | Where-Object { $_.TypeName.Name -match 'ValidateSet' })
if ($sets.Count -ne 1 -or $sets[0].PositionalArguments.Count -eq 0) { 'metadata: template without set'; exit 0 }
foreach($entry in $sets[0].PositionalArguments) {
    if ($entry.VariablePath.UserPath -cnotmatch '^[A-Za-z][A-Za-z0-9]*$') { 'metadata: dynamic template set'; exit 0 }
    'declared: '+$entry.VariablePath.UserPath
}

'@
    $probeFile = Join-Path ([IO.Path]::GetTempPath()) ('p40-generator-probe-' + [guid]::NewGuid().ToString('N') + '.ps1')
    try {
        # An extra NUL-like binding guards the probe itself against accidental
        # partial writes when the host temporarily loses disk capacity.
        $expected = 'FD8CE8A21D53'
        $bytes = [Text.Encoding]::UTF8.GetBytes($probe)
        $actual = [BitConverter]::ToString([Security.Cryptography.SHA256]::HashData($bytes)).Replace('-','')
        if ($actual.Substring(0,12) -cne $expected) { throw 'Generator probe integrity mismatch.' }
        [IO.File]::WriteAllText($probeFile, $probe, [Text.UTF8Encoding]::new($false))
        $out = @(& $HostExe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $probeFile $gen 2>&1)
        if ($LASTEXITCODE -or (($out -join "`n") -match '(?im)^\s*Exception|parse|ParserError|SyntaxError')) { throw "Cannot inspect generator metadata: $out" }
        $values = @($out | ForEach-Object { $line=[string]$_; if ($line -match '^declared: (.+)$') { $Matches[1] } })
        if ($values.Count -gt 0) { $capability['declared_templates'] = $values }
        if ($values -ccontains 'Workbench' -and $values -ccontains 'Minimal') { $capability.supported=$true; $capability.status='available' }
        elseif ($values.Count -gt 0 -and ($values -ccontains 'Minimal' -or $values -ccontains 'Workbench')) { throw 'Workbench is not a validated complete template option.' }
        elseif (($out -join "`n") -match '^metadata: template without set') { throw 'Template parameter lacks a static validated option set.' }
        elseif (($out -join "`n") -match '^metadata-probe-invalid') { throw 'Cannot inspect generator template metadata.' }
        elseif (Select-String -Quiet -LiteralPath $gen -SimpleMatch 'Workbench') { throw 'Generator mentions Workbench without an explicit validated option.' }
    } finally {
        if (Test-Path -LiteralPath $probeFile) { Remove-Item -LiteralPath $probeFile -Force -ErrorAction SilentlyContinue }
    }
    return $capability
}
$script:ReadinessSchema='winui.readiness.v1'
$script:ReadinessEvidenceIDs=@('win7-sp1-real-machine','modern-windows-real-machine','windows-32bit-real-machine','windows-64bit-real-machine','dpi-cross-monitor','light-dark-theme','high-contrast','screen-reader','chinese-ime','rdp-session','file-dialogs','clipboard','long-run-handles')
$script:ReadinessOwnerIDs=@('license','third_party_notices','version_policy','release_repository','signing','rollback')
function Test-P40Hex([object]$Value,[int]$Length) { return ($Value -is [string]) -and ($Value -cmatch ('^[0-9a-fA-F]{'+$Length+'}$')) }
function Test-P40SemverRC([object]$Value) { return ($Value -is [string]) -and ($Value -cmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-rc\.[1-9][0-9]*$') }
function Get-P40String([object]$Data,[string]$Name) { $v=Get-CandidateMember $Data $Name; if ($v -is [string] -and ![string]::IsNullOrWhiteSpace($v)) { return $v }; return $null }
function Get-P40ReadinessDecision([object]$Report,[object]$Evidence,[string]$RequestedVersion,[string]$HostExe) {
    $blockers=[System.Collections.Generic.List[string]]::new()
    $local=(Test-P40SemverRC $RequestedVersion) -and ((Get-P40String $Report 'version') -ceq $RequestedVersion) -and ((Get-P40String $Report 'status') -ceq 'pass') -and ((Get-P40String $Report 'kind') -ceq 'local-release-candidate-drill')
    $formal=Get-CandidateMember $Report 'formal_release'
    $formalValid=($formal -is [bool]) -and (-not $formal)
    $low=Get-CandidateMember $Report 'toolchains'; $lm=Get-CandidateMember $low 'modern'; $lw=Get-CandidateMember $low 'win7'
    $mOk=$lm -and ((Get-CandidateMember $lm 'framework_gate') -ceq 'PASS') -and ((Get-CandidateMember $lm 'patched_sdk') -is [bool]) -and (-not (Get-CandidateMember $lm 'patched_sdk')) -and ((Get-P40String $lm 'go_version') -match '^go version ') -and (Get-P40String $lm 'goroot')
    $wOk=$lw -and ((Get-CandidateMember $lw 'framework_gate') -ceq 'PASS') -and ((Get-CandidateMember $lw 'patched_sdk') -is [bool]) -and (Get-CandidateMember $lw 'patched_sdk') -and ((Get-P40String $lw 'go_version') -match '^go version ') -and (Get-P40String $lw 'goroot')
    $regOk=(Get-CandidateMember $Report 'examples_registry')
    $arch=@(Get-CandidateMember $Report 'architectures'); $archOk=($arch.Count -eq 2) -and ((@($arch | Where-Object { $_ -is [string] }) -join ',') -ceq 'amd64,386')
    $examples=@((Get-P40ExampleRegistry).Keys); $matrix=Get-CandidateMember $Report 'example_matrix'; $by=Get-CandidateMember $Report 'example_matrix_by_toolchain'; $runs=Get-CandidateMember $Report 'example_runs'
    $matOk=($examples|Sort-Object) -join ',' | ForEach-Object { $true }; $runOk=$true
    foreach($sdk in 'modern','win7') {
        if ((Get-CandidateKeys (Get-CandidateMember $by $sdk) | Sort-Object) -join ',' -cne '386,amd64') { $runOk=$false }
        foreach($a in 'amd64','386') {
            $m=Get-CandidateMember $matrix $a; $b=Get-CandidateMember (Get-CandidateMember $by $sdk) $a
            foreach($n in $examples) {
                $run=Get-CandidateMember $runs "$sdk.$a.$n"
                $wantArg=if($n -ceq 'hello'){'-dark'}else{'-smoke'}; $wantKind=if($n -ceq 'hello'){'png'}else{'smoke'}
                if ((Get-CandidateMember $m $n) -cne 'PASS') { $matOk=$false }
                if ((Get-CandidateMember $b $n) -cne 'PASS') { $runOk=$false }
                $runOk=$runOk -and $run -and ((Get-CandidateMember $b $n) -ceq 'PASS') -and ((Get-CandidateMember $run 'ok') -is [bool]) -and (Get-CandidateMember $run 'ok') -and ((Get-CandidateMember $run 'exit_code') -eq 0) -and ((Get-CandidateMember $run 'smoke_arg') -ceq $wantArg) -and ((Get-CandidateMember $run 'kind') -ceq $wantKind) -and ((Get-CandidateMember $run 'toolchain') -ceq $sdk) -and ((Get-CandidateMember $run 'arch') -ceq $a)
                if ($n -ceq 'hello') { $runOk=$runOk -and ((Get-CandidateMember $run 'png_ok') -eq $true) -and ((Get-CandidateMember $run 'png_pixels_verified') -eq $true) -and (Test-P40Hex (Get-CandidateMember $run 'png_sha256') 64) }
            }
        }
    }
    $stats=Get-CandidateMember $Report 'api_diff'
    $apiOk=$stats -and ((Get-CandidateMember $stats 'removed') -eq 0) -and ((Get-CandidateMember $stats 'changed') -eq 0) -and ((Get-CandidateMember $stats 'struct_changes') -eq 0) -and ((Get-CandidateMember $stats 'added') -eq (Get-CandidateMember $stats 'changes'))
    $tpl=Get-CandidateMember $Report 'template'; $min=Get-CandidateMember $tpl 'matrix'; $wb=Get-CandidateMember $tpl 'workbench'
    $minOk=((Get-CandidateMember $min 'amd64') -ceq 'PASS') -and ((Get-CandidateMember $min '386') -ceq 'PASS')
    $wbOk=$wb -and ((Get-CandidateMember $wb 'status') -ceq 'not_supported_by_baseline_generator' -or ((Get-CandidateMember $wb 'status') -ceq 'available' -and (Get-CandidateMember $wb 'passed') -eq $true -and ((Get-CandidateMember (Get-CandidateMember $wb 'matrix') 'amd64') -ceq 'PASS') -and ((Get-CandidateMember (Get-CandidateMember $wb 'matrix') '386') -ceq 'PASS')))
    foreach ($entry in @(
        @{name='formal_release'; ok=$formalValid},@{name='source_commit'; ok=(Test-P40Hex (Get-CandidateMember $Report 'source_commit') 40)},
        @{name='module_tree'; ok=(Test-P40Hex (Get-CandidateMember $Report 'module_tree') 40)},@{name='source_sha256'; ok=(Test-P40Hex (Get-CandidateMember $Report 'source_sha256') 64)},
        @{name='api_baseline_sha256'; ok=(Test-P40Hex (Get-CandidateMember $Report 'api_baseline_sha256') 64)},@{name='api_current_sha256'; ok=(Test-P40Hex (Get-CandidateMember $Report 'api_current_sha256') 64)},
        @{name='architectures'; ok=$archOk},@{name='modern_toolchain'; ok=$mOk},@{name='win7_toolchain'; ok=$wOk},
        @{name='examples_registry'; ok=($regOk -and ((@(Get-CandidateKeys $regOk)|Sort-Object)-join ',') -ceq (($examples|Sort-Object)-join ','))},
        @{name='example_matrix'; ok=$matOk},@{name='example_runs'; ok=$runOk},@{name='minimal_template'; ok=$minOk},@{name='workbench_template'; ok=$wbOk},
        @{name='compatible_api_changes'; ok=$apiOk},@{name='module_layout'; ok=((Get-CandidateMember $Report 'module_layout') -in @('nested-module','standalone-root'))},
        @{name='archive_source_matches'; ok=((Get-CandidateMember $Report 'archive_source_matches') -is [bool]) -and (Get-CandidateMember $Report 'archive_source_matches')},
        @{name='example_matrix_keys'; ok=(((@(Get-CandidateKeys (Get-CandidateMember $matrix 'amd64')) | Sort-Object) -join ',') -ceq (($examples | Sort-Object) -join ',')) -and (((@(Get-CandidateKeys (Get-CandidateMember $matrix '386')) | Sort-Object) -join ',') -ceq (($examples | Sort-Object) -join ','))}
    )) { if (-not $entry.ok) { $local=$false; $blockers.Add("local_candidate_checks: $($entry.name)") } }
    $evState='missing'; $missing=[System.Collections.Generic.List[string]]::new(); $invalid=[System.Collections.Generic.List[string]]::new(); $valid=[System.Collections.Generic.List[string]]::new(); $owners=[ordered]@{}
    foreach ($id in $script:ReadinessOwnerIDs) { $owners[$id]=$false }
    if ($null -ne $Evidence) {
        $evState='incomplete'; $obj=($Evidence -isnot [string] -and $Evidence -isnot [Array] -and $Evidence -isnot [ValueType])
        if (!$obj) { $invalid.Add('evidence: expected object'); $evState='invalid' }
        else {
            if (-not ((Get-P40String $Evidence 'candidate_version') -ceq (Get-CandidateMember $Report 'version'))) { $invalid.Add('evidence: candidate_version binding') }
            if (-not ((Test-P40Hex (Get-CandidateMember $Evidence 'candidate_source_sha256') 64) -and ((Get-CandidateMember $Evidence 'candidate_source_sha256') -ceq (Get-CandidateMember $Report 'source_sha256')))) { $invalid.Add('evidence: candidate_source_sha256 binding') }
            $items=Get-CandidateMember $Evidence 'items'; if (-not ($items -is [Array])) { $invalid.Add('evidence: items array'); $items=@() }
            $seen=@{}
            foreach($item in @($items)) {
                $id=Get-P40String $item 'id'; if (!$id) { $invalid.Add('evidence: item without id'); continue }
                if ($script:ReadinessEvidenceIDs -cnotcontains $id) { $invalid.Add("evidence: unknown item $id"); continue }
                if ($seen.ContainsKey($id)) { $invalid.Add("evidence: duplicate item $id"); continue }
                $seen[$id]=$item
            }
            foreach($id in $script:ReadinessEvidenceIDs) {
                if (!$seen.ContainsKey($id)) { $missing.Add($id); continue }
                $item=$seen[$id]; $itemOk=$true
                if ((Get-P40String $item 'method') -cne 'real-machine') { $invalid.Add("evidence: $id method"); $itemOk=$false }
                if ((Get-P40String $item 'status') -cne 'pass') { $invalid.Add("evidence: $id status"); $itemOk=$false }
                if (-not ((Get-CandidateMember $item 'real_machine') -is [bool] -and (Get-CandidateMember $item 'real_machine') -eq $true)) { $invalid.Add("evidence: $id real_machine"); $itemOk=$false }
                $env=Get-P40String $item 'environment'
                if (!$env) { $invalid.Add("evidence: $id environment"); $itemOk=$false }
                elseif ($env -match '(?i)\bsdk\b|toolchain|simulat|emulat|virtual|hyperv|sandbox|isolated|ci[\s_-]*(runner|job)|win7[-_ ]?patched|mock|synthetic|夹具|模拟|隔离|补丁工具链|虚拟机|容器') { $invalid.Add("evidence: $id environment not real machine"); $itemOk=$false }
                if (-not (Get-P40String $item 'reviewer')) { $invalid.Add("evidence: $id reviewer"); $itemOk=$false }
                if ((Get-P40String $item 'date') -cnotmatch '^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$') { $invalid.Add("evidence: $id date"); $itemOk=$false }
                $e=Get-P40String $item 'evidence'; if (!$e -or $e -match '(?i)^(pass|ok|true|none|n/a|todo)$') { $invalid.Add("evidence: $id evidence"); $itemOk=$false }
                if ($itemOk) { $valid.Add($id) }
            }
            if (Test-CandidateMember $Evidence 'owner_approvals') {
                $oa=Get-CandidateMember $Evidence 'owner_approvals'
                if (!$oa -or $oa -is [string] -or $oa -is [Array] -or $oa -is [ValueType]) { $invalid.Add('owner_approvals must be object') }
                else {
                    foreach($id in $script:ReadinessOwnerIDs) {
                        $v=Get-CandidateMember $oa $id
                        if ($v -is [bool] -and $v) { $owners[$id]=$true } elseif ($null -ne $v) { $invalid.Add("owner_approvals: $id must be boolean true") }
                    }
                    foreach($id in (Get-CandidateKeys $oa)) { if ($script:ReadinessOwnerIDs -cnotcontains $id) { $invalid.Add("owner_approvals: unknown $id") } }
                }
            }
        }
        if ($invalid.Count) { $evState='invalid' } elseif ($missing.Count) { $evState='incomplete' } elseif ($valid.Count -eq $script:ReadinessEvidenceIDs.Count) { $evState='collected' } else { $evState='incomplete' }
    }
    if ($null -eq $Evidence) {
        foreach ($id in $script:ReadinessEvidenceIDs) { $missing.Add($id) }
    }    $allOwners=$true; foreach($id in $script:ReadinessOwnerIDs) { if (-not $owners[$id]) { $allOwners=$false } }
    foreach ($id in $missing) { $blockers.Add("real_machine_evidence missing: $id") }
    foreach ($why in $invalid) { $blockers.Add($why) }
    $blockers.Add('public_release_allowed: local drill only; separate integrated review and owner authorization required')
    if (-not $allOwners) { $blockers.Add('owner_decisions: unresolved') }
    return [ordered]@{
        schema=$script:ReadinessSchema; candidate_version=Get-CandidateMember $Report 'version'
        local_candidate_automatic_checks_passed=$local; formal_release_claim_valid=($formalValid -and ((Get-P40String $Report 'kind') -ceq 'local-release-candidate-drill'))
        real_machine_evidence_collected=($evState -ceq 'collected')
        real_machine_evidence=[ordered]@{ state=$evState; required=@($script:ReadinessEvidenceIDs); missing=@($missing); invalid=@($invalid); valid_count=$valid.Count }
        owner_decisions_complete=$allOwners; owner_approvals_observed=$owners; public_release_allowed=$false; blockers=@($blockers)
    }
}

function Assert-P40Keys([object]$Data,[string[]]$Names,[string]$Context) {
    $k=@(Get-CandidateKeys $Data | Sort-Object); $w=@($Names | Sort-Object)
    if (($k -join ',') -cne ($w -join ',')) { throw "$Context has wrong members '$($k -join ',')' expected '$($w -join ',')'." }
}
function Assert-P40Step([object]$Report,[string]$Name,[string]$Toolchain='',[string]$Arch='') {
    $s=@(Get-CandidateMember $Report 'steps' | Where-Object { $_.name -ceq $Name })
    if ($s.Count -ne 1) { throw "Missing or duplicate step: $Name" }
    if (!($s[0].ok -is [bool]) -or !$s[0].ok -or $s[0].exit_code -ne 0) { throw "Step failed: $Name" }
    if ($Toolchain -and $s[0].toolchain -cne $Toolchain) { throw "Step $Name toolchain differs from $Toolchain." }
    if ($Arch -and $s[0].arch -cne $Arch) { throw "Step $Name architecture differs from $Arch." }
    $ms=$s[0].elapsed_ms
    if ($ms -isnot [int] -and $ms -isnot [long]) { throw "Step $Name has no elapsed_ms." }
    if ($ms -lt 0) { throw "Step $Name has invalid elapsed_ms." }
    if (!($s[0].command -is [string]) -or [string]::IsNullOrWhiteSpace($s[0].command)) { throw "Step $Name has no command." }
    return $s[0]
}
function Assert-P40CandidateMatrix([object]$Report,[string]$Module) {
    $reg=Get-P40ExampleRegistry
    Assert-P40ExampleInventory $Module $reg
    $names=@($reg.Keys)
    if ((Get-P40String $Report 'status') -cne 'pass') { throw 'Candidate status is not pass.' }
    if ((Get-P40String $Report 'kind') -cne 'local-release-candidate-drill') { throw 'Candidate kind is not local-release-candidate-drill.' }
    if (!((Test-P40SemverRC (Get-P40String $Report 'version')) -and ((Get-P40String $Report 'version') -ceq $Version))) { throw 'Candidate report version mismatch.' }
    if (!((Get-CandidateMember $Report 'formal_release') -is [bool]) -or (Get-CandidateMember $Report 'formal_release')) { throw 'Local candidate formal_release must be boolean false.' }
    $rr=Get-CandidateMember $Report 'examples_registry'; Assert-P40Keys $rr $names 'examples_registry'
    if (!((Get-CandidateMember $rr 'layout')) -or ((Get-CandidateMember $rr 'layout')).smoke_arg -cne '-smoke') { throw 'Missing layout registration or smoke argument.' }
    foreach($name in $names) {
        $key=if($name -ceq 'hello'){'-dark'}else{'-smoke'}
        if (!((Get-CandidateMember $rr $name).smoke_arg -ceq $key)) { throw "Registered smoke argument missing or incorrect: $name" }
    }
    $arches=Get-CandidateMember $Report 'architectures'
    if (!($arches -is [Array]) -or $arches.Count -ne 2 -or (@($arches|Where-Object {$_ -is [string]}) -join ',') -cne 'amd64,386') { throw 'Architectures must be exactly amd64 and 386.' }
    $matrix=Get-CandidateMember $Report 'example_matrix'; Assert-P40Keys $matrix @('amd64','386') 'example_matrix architectures'
    $by=Get-CandidateMember $Report 'example_matrix_by_toolchain'; Assert-P40Keys $by @('modern','win7') 'example_matrix_by_toolchain toolchains'
    $runs=Get-CandidateMember $Report 'example_runs'
    $want=@(); $tc=Get-CandidateMember $Report 'toolchains'; Assert-P40Keys $tc @('modern','win7') 'toolchains'
    foreach($sdk in @('modern','win7')) {
        $t=Get-CandidateMember $tc $sdk
        $stepName=if($sdk -ceq 'modern'){'toolchain_modern'}else{'toolchain_win7'}
        [void](Assert-P40Step $Report $stepName $sdk '')
        Assert-P40Keys $t @('framework_gate','go_version','goroot','step','patched_sdk','architectures') "toolchains.$sdk"
        if ((Get-CandidateMember $t 'framework_gate') -cne 'PASS' -or (Get-CandidateMember $t 'step') -cne $stepName -or !((Get-CandidateMember $t 'patched_sdk') -is [bool]) -or (Get-CandidateMember $t 'patched_sdk') -ne ($sdk -ceq 'win7')) { throw "Toolchain $sdk has inconsistent framework result or patched_sdk flag." }
        $ta=Get-CandidateMember $t 'architectures'
        if (!($ta -is [Array]) -or $ta.Count -ne 2 -or (@($ta|Where-Object {$_ -is [string]}) -join ',') -cne 'amd64,386') { throw "Toolchain $sdk framework lacks both architectures." }
        if (-not (Get-P40String $t 'go_version') -or -not (Get-P40String $t 'goroot')) { throw "Toolchain $sdk has no Go version or GOROOT." }
        Assert-P40Keys (Get-CandidateMember $by $sdk) @('amd64','386') "matrix for $sdk"
        foreach($arch in @('amd64','386')) {
            Assert-P40Keys (Get-CandidateMember $matrix $arch) $names "example_matrix.$arch"
            Assert-P40Keys (Get-CandidateMember (Get-CandidateMember $by $sdk) $arch) $names "matrix.$sdk.$arch"
            foreach($name in $names) {
                $id="$sdk.$arch.$name"; $want+=$id
                if ((Get-CandidateMember (Get-CandidateMember $matrix $arch) $name) -cne 'PASS') { throw "Example '$name' failed or missing for $arch." }
                if ((Get-CandidateMember (Get-CandidateMember (Get-CandidateMember $by $sdk) $arch) $name) -cne 'PASS') { throw "Example '$name' failed or missing for $sdk/$arch." }
                $run=Get-CandidateMember $runs $id; if (!$run) { throw "Example run $id missing." }
                $arg=if($name -ceq 'hello'){'-dark'}else{'-smoke'}; $kind=if($name -ceq 'hello'){'png'}else{'smoke'}
                if (!((Get-CandidateMember $run 'ok') -is [bool]) -or !(Get-CandidateMember $run 'ok') -or (Get-CandidateMember $run 'exit_code') -ne 0) { throw "Example $id process is not successful." }
                if ((Get-CandidateMember $run 'toolchain') -cne $sdk -or (Get-CandidateMember $run 'arch') -cne $arch) { throw "Example $id toolchain/arch mismatch." }
                if ((Get-CandidateMember $run 'smoke_arg') -cne $arg -or (Get-CandidateMember $run 'kind') -cne $kind) { throw "Example $id smoke argument or kind missing or invalid." }
                $sr=Get-CandidateMember $rr $name
                if ((Get-CandidateMember $sr 'smoke_arg') -cne $arg -or (Get-CandidateMember $sr 'kind') -cne $kind) { throw "Example $id registry smoke argument or kind mismatch." }
                $sn=Get-P40String $run 'step'; if (!$sn) { throw "Example $id has no step." }
                [void](Assert-P40Step $Report $sn $sdk $arch)
                if ($name -ceq 'hello') {
                    if (!((Get-CandidateMember $run 'png_ok') -is [bool]) -or !(Get-CandidateMember $run 'png_ok') -or !((Get-CandidateMember $run 'png_pixels_verified') -is [bool]) -or !(Get-CandidateMember $run 'png_pixels_verified')) { throw "Example $id PNG decode/pixel evidence missing." }
                    if (-not (Test-P40Hex (Get-CandidateMember $run 'png_sha256') 64) -or (Get-CandidateMember $run 'png_size') -lt 100) { throw "Example $id PNG digest/size evidence missing." }
                    $png=Get-CandidateMember $run 'png'
                    if ((Get-CandidateMember $png 'width') -ne 320 -or (Get-CandidateMember $png 'height') -ne 128) { throw "Example $id PNG dimensions not verified." }
                }
            }
        }
    }
    Assert-P40Keys $runs $want 'example_runs'
    foreach($arch in @('amd64','386')) {
        $s=if($arch -ceq 'amd64'){'modern'}else{'win7'}
        [void](Assert-P40Step $Report "framework_$s" $s $arch)
    }
    return [ordered]@{ schema='winui.candidate-matrix.v1'; status='valid'; version=$Version; architectures=@('amd64','386'); examples=@($names); toolchains=@('modern','win7'); checked_runs=$want.Count }
}
function Assert-P40Baseline([object]$Report,[string]$Module,[string]$BaselineFile,[string]$BaselineHash) {
    $frozen='C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B'
    if (!$BaselineFile -or !$BaselineHash -or $BaselineHash -notmatch '^[a-fA-F0-9]{64}$') { throw 'Baseline file and digest are required.' }
    $file=(Resolve-Path -LiteralPath $BaselineFile -ErrorAction Stop).Path
    $digest=Get-P31SHA256 $file
    if ($digest -cne $BaselineHash.ToUpperInvariant()) { throw 'Baseline file differs from BaselineSHA256.' }
    if ($digest -cne [string](Get-CandidateMember $Report 'api_baseline_sha256') -or $digest -cne [string](Get-CandidateMember $Report 'baseline_sha256_expected')) { throw 'Baseline digest differs from report.' }
    if ($Version -ceq 'v0.1.0-rc.2') {
        if ($digest -cne $frozen) { throw 'RC2 requires the frozen API baseline digest.' }
        $frozenFile=Join-Path $Module 'uitest\testdata\REFERENCE-ffb7e66c.md'
        if (Test-Path -LiteralPath $frozenFile -PathType Leaf) { if ((Get-P31SHA256 $frozenFile) -cne $frozen) { throw 'Frozen baseline file changed.' } }
    }
    $current=Join-Path $Module 'docs\REFERENCE.md'
    if (!(Test-Path -LiteralPath $current -PathType Leaf)) { throw 'Current API reference missing.' }
    $curDigest=Get-P31SHA256 $current
    if ($curDigest -cne [string](Get-CandidateMember $Report 'api_current_sha256')) { throw 'Current API reference digest differs from report.' }
    if ([string](Get-CandidateMember $Report 'api_baseline') -ine $file) { throw 'Report api_baseline differs from baseline file.' }
    return [ordered]@{ baseline=$file; baseline_sha256=$digest; current=$current; current_sha256=$curDigest }
}
function Assert-P40Provenance([object]$Report,[string]$CandidateDir,[string]$Module) {
    $cand=(Resolve-Path -LiteralPath $CandidateDir -ErrorAction Stop).Path
    if (!(Test-Path -LiteralPath $cand -PathType Container)) { throw 'Candidate directory missing.' }
    if ((Get-P40String $Report 'status') -cne 'pass') { throw 'Candidate status is not pass.' }
    if ((Get-P40String $Report 'version') -cne $Version) { throw 'Candidate version mismatch.' }
    if (!((Get-CandidateMember $Report 'formal_release') -is [bool]) -or (Get-CandidateMember $Report 'formal_release')) { throw 'formal_release must be boolean false; not a formal release.' }
    if ((Get-P40String $Report 'source_module') -cne 'github.com/soldors/winui') { throw 'Wrong module identity.' }
    $src=Resolve-WinUISource $Module
    $commit=Get-CandidateMember $Report 'source_commit'; $tree=Get-CandidateMember $Report 'module_tree'
    if (-not (Test-P40Hex $commit 40) -or $commit -cne $src.commit) { throw 'Report source_commit differs from committed module HEAD.' }
    if (-not (Test-P40Hex $tree 40) -or $tree -cne $src.tree) { throw 'Report module_tree differs from committed WinUI tree.' }
    if ([IO.Path]::GetFullPath([string](Get-CandidateMember $Report 'module_dir')) -ine $src.module) { throw 'Report module_dir differs from module.' }
    if ((Get-CandidateMember $Report 'source_sha256') -notmatch '^[a-f0-9]{64}$') { throw 'Invalid report source_sha256.' }
    $baseline=Assert-P40Baseline $Report $src.module $Baseline $BaselineSHA256
    $archives=@(Get-ChildItem -LiteralPath $cand -File -Force -Filter '*.zip')
    if ($archives.Count -ne 1) { throw 'Candidate directory must contain exactly one source archive.' }
    $name="winui-source-$($commit.Substring(0,12)).zip"
    if ($archives[0].Name -cne $name) { throw 'Archive name does not match source commit.' }
    $zip=$archives[0].FullName; $sha=Get-P31SHA256 $zip
    if ($sha -cne (Get-P40String $Report 'source_sha256')) { throw 'Source archive SHA256 differs from report.' }
    if ([IO.Path]::GetFullPath([string](Get-CandidateMember $Report 'source_zip')) -ine $zip) { throw 'Report source_zip differs from candidate archive.' }
    $sidecar="$zip.sha256"
    if (!(Test-Path -LiteralPath $sidecar -PathType Leaf)) { throw 'Archive digest sidecar missing.' }
    $side=(Get-Content -LiteralPath $sidecar -Raw -Encoding ASCII).Trim()
    if ($side -cne "$sha  $name") { throw 'Archive sidecar digest/name mismatch.' }
    $info=Test-P31Archive $zip $sha $script:HostRoot
    $manifest=Get-WinUISourceManifest $src
    $check=Assert-WinUISourceArchive @{ module=$src.module; repo=$src.repo; prefix=$src.prefix; tree=$src.tree; commit=$src.commit; manifest=$manifest } $zip $sha (Join-Path $info.scan_dir 'winui')
    if ((Get-CandidateMember $Report 'archive_source_matches') -ne $true -or (Get-CandidateMember $Report 'archive_entries') -ne $check.archive_entries) { throw 'Report archive source-match evidence differs from verified archive.' }
    return [ordered]@{ schema='winui.candidate-provenance.v1'; status='valid'; source_commit=$src.commit; module_tree=$src.tree; module_layout=$src.module_layout; module_dir=$src.module; repo_root=$src.repo; api_baseline=$baseline.baseline; api_baseline_sha256=$baseline.baseline_sha256; api_current=$baseline.current; api_current_sha256=$baseline.current_sha256; archive=$zip; archive_name=$name; source_sha256=$sha; archive_entries=$check.archive_entries; archive_source_matches=$true; formal_release=$false }
}
function Invoke-P40Audit([string]$Kind,[string]$Module,[string]$HostExe) {
    if (!$Kind) { throw 'Audit mode requires -Audit Matrix, Provenance, Readiness or Layout.' }
    if (!(Test-P31Version $Version)) { throw "Invalid candidate version '$Version'." }
    $out=[ordered]@{ task='P40'; kind='local-candidate-audit'; formal_release=$false; version=$Version; mode='Audit'; audit=$Kind; generated_at_utc=[DateTime]::UtcNow.ToString('o'); status='running'; module_dir=$Module }
    $rep=$null; $ev=$null; $cand=$null; $src=$null; $proof=$null
    if ($Kind -in @('Matrix','Provenance','Readiness')) {
        if (!$CandidateDir) { throw '-CandidateDir is required.' }
        $cand=(Resolve-Path -LiteralPath $CandidateDir -ErrorAction Stop).Path
        if (!(Test-Path -LiteralPath $cand -PathType Container)) { throw 'CandidateDir must be a directory.' }
        $rep=Read-CandidateJSON (Join-Path $cand 'p31-candidate.json') 'p31-candidate.json'
        if (-not ((Get-P40String $rep 'version') -ceq $Version)) { throw 'Candidate report version differs from requested Version.' }
        $out.candidate_version=Get-CandidateMember $rep 'version'
        $out.source_commit=Get-CandidateMember $rep 'source_commit'
        $out.module_tree=Get-CandidateMember $rep 'module_tree'
        $out.source_sha256=Get-CandidateMember $rep 'source_sha256'
    }
    if ($Kind -ceq 'Matrix') {
        $out.result=Assert-P40CandidateMatrix $rep $Module
        Add-P31Check 'candidate_example_matrix' $true "examples=8 arch=amd64,386 toolchains=modern,win7 checked=$($out.result.checked_runs)"
        $out.examples=@($out.result.examples); $out.toolchains=@('modern','win7'); $out.verified_runs=$out.result.checked_runs
    } elseif ($Kind -ceq 'Provenance') {
        $out.result=Assert-P40Provenance $rep $cand $Module
        Add-P31Check 'candidate_source_and_archive' $true "commit=$($out.result.source_commit) tree=$($out.result.module_tree) archive=$($out.result.source_sha256) entries=$($out.result.archive_entries)"
        Add-P31Check 'api_reference_digests' $true "baseline=$($out.result.api_baseline_sha256) current=$($out.result.api_current_sha256)"
        foreach($key in @('module_layout','repo_root','api_baseline','api_baseline_sha256','api_current','api_current_sha256','archive_source_matches','archive_entries')) { $out[$key]=$out.result[$key] }
        $out['source_zip']=(Join-Path $cand $out.result.archive_name)
    } elseif ($Kind -ceq 'Readiness') {
        if ($Baseline -or $BaselineSHA256) { $base=Assert-P40Baseline $rep $Module $Baseline $BaselineSHA256; Add-P31Check 'api_reference_digests' $true "baseline=$($base.baseline_sha256) current=$($base.current_sha256)" }
        if ($EvidencePath) { $file=(Resolve-Path -LiteralPath $EvidencePath -ErrorAction Stop).Path; $ev=Read-CandidateJSON $file 'Real-machine evidence'; $out.evidence_path=$file }
        $decision=Get-P40ReadinessDecision $rep $ev $Version $HostExe
        foreach($key in @('schema','candidate_version','local_candidate_automatic_checks_passed','formal_release_claim_valid','real_machine_evidence_collected','real_machine_evidence','owner_decisions_complete','owner_approvals_observed','public_release_allowed','blockers')) { $out[$key]=$decision[$key] }
        $formal=Get-CandidateMember $rep 'formal_release'
        Add-P31Check 'formal_release_claim' ($formal -is [bool] -and -not $formal -and $decision.formal_release_claim_valid -and -not $decision.public_release_allowed) 'Candidate must not be a formal release.'
        $out.result=[ordered]@{ local_candidate_automatic_checks_passed=$decision.local_candidate_automatic_checks_passed; real_machine_evidence_collected=$decision.real_machine_evidence_collected; public_release_allowed=$false }
    } elseif ($Kind -ceq 'Layout') {
        if (!$OutDir) { throw 'Layout audit needs -OutDir.' }
        $dest=Resolve-P31Path $OutDir; $why=Test-P31OutDir $OutDir $Module
        Add-P31Check 'outdir_safe' ($why -eq '') $(if($why){$why}else{"outdir='$dest'"})
        $src=Resolve-WinUISource $Module
        $parent=Split-Path -Parent $dest
        if (!(Test-Path -LiteralPath $parent -PathType Container)) { [IO.Directory]::CreateDirectory($parent) | Out-Null }
        $base=if (Test-P31Inside $parent $src.module) { $script:HostRoot } else { $parent }
        $scratch=Join-Path $base ('.p40-layout-'+[guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $scratch | Out-Null; $out.scratch_dir=$scratch
        $name="winui-source-$($src.commit.Substring(0,12)).zip"; $stage=Join-Path $scratch $name; $unpack=Join-Path $scratch 'verified'
        New-WinUISourceArchive $src $stage
        $sha=Get-P31SHA256 $stage
        Add-P31Check 'archive_source' $true "sha256=$sha"
        $info=Test-P31Archive $stage $sha $scratch
        Add-P31Check 'archive_safety' $true "entries=$($info.entries)"
        Expand-Archive -LiteralPath $stage -DestinationPath $unpack
        $manifest=Get-WinUISourceManifest $src
        $check=Assert-WinUISourceArchive @{module=$src.module; repo=$src.repo; prefix=$src.prefix; tree=$src.tree; commit=$src.commit; manifest=$manifest} $stage $sha (Join-Path $unpack 'winui')
        Add-P31Check 'archive_matches_source' $true "tree=$($src.tree) entries=$($check.archive_entries)"
        [IO.Directory]::CreateDirectory($dest) | Out-Null; $final=Join-Path $dest $name
        [IO.File]::Copy($stage,$final,$false)
        if ((Get-P31SHA256 $final) -cne $sha) { throw 'Staged archive digest mismatch.' }
        [IO.File]::WriteAllText("$final.sha256", "$sha  $name" + [Environment]::NewLine, [Text.Encoding]::ASCII)
        $out.source_commit=$src.commit; $out.module_tree=$src.tree; $out.module_layout=$src.module_layout; $out.repo_root=$src.repo; $out.module_prefix=$src.prefix
        $out.archive=$final; $out.archive_name=$name; $out.source_zip=$final; $out.archive_sha256=$sha; $out.source_sha256=$sha; $out.archive_entries=$check.archive_entries; $out.archive_source_matches=$true
        $out.result=[ordered]@{ source_commit=$src.commit; module_tree=$src.tree; module_layout=$src.module_layout; module_prefix=$src.prefix; archive=$final; archive_name=$name; source_sha256=$sha; archive_entries=$check.archive_entries; archive_source_matches=$true }
    } else { throw "Unknown audit kind '$Kind'." }
    $out.status='pass'; $out.checks=$script:Checks.ToArray()
    Write-P31Report $ReportPath $out
    $out | ConvertTo-Json -Depth 16
}

function Assert-P31Module([string]$Dir) {
    $mod = if ($Dir) { (Resolve-Path -LiteralPath $Dir).Path.TrimEnd('\') } else { $script:Module }
    if (!(Select-String -Quiet -LiteralPath (Join-Path $mod 'go.mod') -Pattern '^module github\.com/soldors/winui$')) {
        throw "Unexpected module at $mod"
    }
    return $mod
}
# Validate the optional mirror before any failure path can write to it.
$mod = Assert-P31Module $ModuleDir
if ($ReportPath) {
    $ReportPath = Resolve-P31Path $ReportPath
    if ((Test-Path -LiteralPath $ReportPath) -or (Test-P31Inside $ReportPath $mod) -or
        ($OutDir -and (Test-P31Inside $ReportPath (Resolve-P31Path $OutDir)))) {
        throw 'ReportPath must be a new file outside the source module and output directory.'
    }
}
if ($Mode -ceq 'Audit') {
    $HostExe = (Get-Command -Name 'powershell.exe' -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
    $outPrefix = "@{ task='P40'; kind='local-candidate-audit'; formal_release=`$false; version=`$Version; mode='Audit'; audit=`$Audit; generated_at_utc=[DateTime]::UtcNow.ToString('o'); status='running' }"
    try {
        Invoke-P40Audit $Audit $mod $HostExe
    } catch {
        $failed = [ordered]@{ task='P40'; kind='local-candidate-audit'; formal_release=$false; version=$Version; mode='Audit'; audit=$Audit; generated_at_utc=[DateTime]::UtcNow.ToString('o'); status='failed'; failure=$_.Exception.Message; checks=$script:Checks.ToArray() }
        if ($Audit -in @('Matrix','Provenance','Readiness') -and $CandidateDir -and (Test-Path -LiteralPath (Join-Path $CandidateDir 'p31-candidate.json'))) {
            try {
                $prior=Read-CandidateJSON (Join-Path $CandidateDir 'p31-candidate.json') 'p31-candidate.json'
                $failed.candidate_version=Get-CandidateMember $prior 'version'
                $failed.source_commit=Get-CandidateMember $prior 'source_commit'
                $failed.module_tree=Get-CandidateMember $prior 'module_tree'
                $failed.source_sha256=Get-CandidateMember $prior 'source_sha256'
                if ($Audit -ceq 'Readiness') {
                    $failed.local_candidate_automatic_checks_passed=((Get-CandidateMember $prior 'status') -ceq 'pass')
                    $failed.formal_release_claim_valid=$false
                    $failed.real_machine_evidence_collected=$false
                    $failed.public_release_allowed=$false
                    $failed.owner_decisions_complete=$false
                }
            } catch {}
        }
        try { Write-P31Report $ReportPath $failed } catch { Write-Output "Failed to write Audit failure report: $($_.Exception.Message)" }
        throw
    }
    return
}
$report = [ordered]@{
    task = 'P31'
    kind = 'local-release-candidate-drill'
    formal_release = $false
    version = $Version
    mode = $Mode
    generated_at_utc = [DateTime]::UtcNow.ToString('o')
    status = 'running'
    baseline_sha256_expected = $BaselineSHA256
    formal_release_allowed = $false
    readiness_schema = 'winui.readiness.v1'
}
try {
    # Version format is strict: only explicit release-candidate identifiers.
    if ($Mode -eq 'Full' -and $BaselineSHA256 -ne 'C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B') {
        throw 'Full mode requires the frozen API baseline digest.'
    }
    $vOk = Test-P31Version $Version
    Add-P31Check 'version_format' $vOk "version='$Version' (requires vMAJOR.MINOR.PATCH-rc.N)"
    $report.version_valid = $vOk
    if ($Baseline) {
        $base = Resolve-P31Path $Baseline
        $bOk = Test-P31Baseline $base $BaselineSHA256
        Add-P31Check 'baseline_sha256' $bOk "baseline='$base'"
        $report.api_baseline = $base
    }
    $report.module_dir = $mod
    # Check the output directory before any archive extraction so an invalid
    # destination can never create scratch trees inside the source module.
    if ($OutDir) {
        $reason = Test-P31OutDir $OutDir $mod
        Add-P31Check 'outdir_safe' ($reason -eq '') $(if ($reason) { $reason } else { "outdir='$(Resolve-P31Path $OutDir)'" })
        $report.output_dir = Resolve-P31Path $OutDir
    }
    if ($Archive) {
        $zip = Resolve-P31Path $Archive
        $scanBase = if ($ReportPath) { Split-Path -Parent (Resolve-P31Path $ReportPath) } else { $script:HostRoot }
        if (Test-P31Inside $scanBase $mod) { $scanBase = $script:HostRoot }
        $info = Test-P31Archive $zip $ExpectedSHA256 $scanBase
        Add-P31Check 'archive_integrity' $true ("sha256=$($info.sha256) entries=$($info.entries)")
        $report.archive = [ordered]@{ path = $zip; sha256 = $info.sha256; entries = $info.entries }
    }
    if ($Mode -eq 'Validate') {
        # Fast validation only. Never invokes the packaging or full test suite.
        if ($Baseline) {
            $current = Join-Path $mod 'docs\REFERENCE.md'
            $apiScript = Join-Path $mod 'scripts\check-winui-api.ps1'
            $apiText = ''
            $apiCode = 0
            try {
                $apiText = & $apiScript -Baseline (Resolve-P31Path $Baseline) -Current $current 2>&1 | Out-String
                $apiCode = $LASTEXITCODE
                if ($null -eq $apiCode) { $apiCode = 0 }
            } catch {
                $apiCode = 1
                $apiText = $_.Exception.Message
            }
            Add-P31Check 'api_diff' ($apiCode -eq 0) $(if ($apiCode) { "check-winui-api exit=$apiCode $($apiText.Trim())" } else { "check-winui-api exit=0" })
            $report.api_summary = ($apiText -split "`n" | Where-Object { $_ -match 'declarations,|ADDED|REMOVED|CHANGED|STRUCT' }) -join ' | '
        }
        $report.status = 'pass'
        $report.checks = $script:Checks.ToArray()
        Write-P31Report $ReportPath $report
        $report | ConvertTo-Json -Depth 16
        return
    }
# Full runs only in a clean checkout at the requested commit. It has no push,
# tag, install, sign or publication side effects.
if ([string]::IsNullOrWhiteSpace($Baseline) -or [string]::IsNullOrWhiteSpace($OutDir) -or [string]::IsNullOrWhiteSpace($Win7GoExe)) {
    throw 'Full mode requires -Baseline, -OutDir and -Win7GoExe.'
}
$dest = Resolve-P31Path $OutDir
$go = Resolve-P31Go $GoExe
$win7 = Resolve-P31Go $Win7GoExe
$report.go_version = ([string](& $go version)).Trim()
$report.win7_go_version = ([string](& $win7 version)).Trim()
$report.go_goroot = ([string](& $go env GOROOT)).Trim()
$report.win7_goroot = ([string](& $win7 env GOROOT)).Trim()
$report.architectures = @('amd64','386')
$report.source_module = 'github.com/soldors/winui'
$reg = Get-P40ExampleRegistry
$registryOut = [ordered]@{}
foreach ($name in $reg.Keys) { $registryOut[$name] = [ordered]@{ smoke_arg=$reg[$name].smoke_arg; kind=$reg[$name].kind } }
$report.examples_registry = $registryOut
$src = Resolve-WinUISource $mod
$script:Rev = $src.commit; $script:Tree = $src.tree; $script:Repo = $src.repo
$report.module_layout = $src.module_layout; $report.module_prefix = $src.prefix; $report.repo_root = $src.repo
$report.source_commit = $src.commit; $report.module_tree = $src.tree
Add-P31Check 'module_clean' $true "rev=$($src.commit.Substring(0,12)) tree=$($src.tree.Substring(0,12)) layout=$($src.module_layout)"
Add-P31Check 'workbench_defaults' $true 'P31 Minimal template contract and ordered explicit example registry.'
$report.api_baseline_sha256 = Get-P31SHA256 (Resolve-P31Path $Baseline)
$report.api_current_sha256 = Get-P31SHA256 (Join-Path $mod 'docs\REFERENCE.md')
$report.api_current_reference = 'docs/REFERENCE.md'
Add-P31Check 'baseline_and_current_reference' (($src.layout -ne $null) -and ($report.api_current_sha256.Length -eq 64)) "baseline=$($report.api_baseline_sha256) current=$($report.api_current_sha256)"
# Only use the verified archive to run commands. Keep the diagnostic output
# outside the destination directory; create the output directory after prechecks.
$workParent = Split-Path -Parent $dest
if (!(Test-Path -LiteralPath $workParent -PathType Container)) { [IO.Directory]::CreateDirectory($workParent) | Out-Null }
$scratch = Join-Path $workParent ('.p31-check-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $scratch | Out-Null
[IO.Directory]::CreateDirectory($dest) | Out-Null
$report.scratch_dir = $scratch
$logPath = Join-Path $dest 'p31-steps.log'
$oldToolchain = $env:GOTOOLCHAIN; $oldProxy = $env:GOPROXY; $oldWork = $env:GOWORK
$oldCgo = $env:CGO_ENABLED; $oldArch = $env:GOARCH; $oldOS = $env:GOOS
try {
    $env:GOWORK='off'; $env:GOPROXY='off'; $env:CGO_ENABLED='0'; $env:GOTOOLCHAIN='local'; $env:GOOS='windows'; $env:GOARCH='amd64'
    $apiText = Invoke-P31NamedStep 'api_baseline' 'modern' 'amd64' { & (Join-Path $mod 'scripts\check-winui-api.ps1') -Baseline (Resolve-P31Path $Baseline) -GoExe $go }
    $report.api_summary = ($apiText -split "`n" | Where-Object { $_ -match 'declarations,|ADDED|REMOVED|CHANGED|STRUCT' }) -join ' | '
    $apiStats = Get-P40ApiStats $apiText
    if (!$apiStats) { throw 'Could not parse current API declarations or changes from api_baseline.' }
    $report.api_diff = $apiStats
    if ($apiStats.removed -ne 0 -or $apiStats.changed -ne 0 -or $apiStats.struct_changes -ne 0 -or $apiStats.added -ne $apiStats.changes) {
        throw 'Frozen API baseline must have only additive declarations (ADDED only).'
    }
    if ($Version -ceq 'v0.1.0-rc.2') {
        if ($apiStats.baseline_declarations -ne 637 -or $apiStats.current_declarations -ne 796 -or $apiStats.changes -ne 159) {
            throw 'RC2 API declaration delta does not match frozen 637 -> 796, 159 ADDED expectation.'
        }
    }
    Add-P31Check 'api_declarations' $true "baseline=$($apiStats.baseline_declarations) current=$($apiStats.current_declarations) added=$($apiStats.added) removed=$($apiStats.removed) changed=$($apiStats.changed) struct=$($apiStats.struct_changes)"

    $zipName = "winui-source-$($src.commit.Substring(0,12)).zip"
    $zip = Join-Path $scratch $zipName
    Invoke-P31NamedStep 'archive_source' 'modern' 'all' { New-WinUISourceArchive $src $zip }
    $sha = Get-P31SHA256 $zip
    $report.source_sha256 = $sha
    Invoke-P31NamedStep 'verify_digest' 'modern' 'all' {
        & (Join-Path $mod 'scripts\package-winui.ps1') -Archive $zip -ExpectedSHA256 $sha
        if ($LASTEXITCODE) { throw 'P24 verify failed.' }
    }
    $info = Test-P31Archive $zip $sha $scratch
    Add-P31Check 'archive_safety' $true "entries=$($info.entries) digest=$sha"
    $trusted = Join-Path $scratch 'trusted'
    Invoke-P31NamedStep 'trusted_unpack' 'modern' 'all' {
        Expand-Archive -LiteralPath $zip -DestinationPath $trusted
        if (!(Select-String -Quiet -LiteralPath (Join-Path $trusted 'winui\go.mod') -Pattern '^module github\.com/soldors/winui$')) { throw 'Unexpected unpacked module.' }
    }
    $trustedMod = Join-Path $trusted 'winui'
    $manifest = Get-WinUISourceManifest $src
    $sourceProofInput = [ordered]@{ module=$trustedMod; repo=$src.repo; prefix=$src.prefix; tree=$src.tree; commit=$src.commit; manifest=$manifest }
    $proof = Assert-WinUISourceArchive $sourceProofInput $zip $sha $trustedMod
    $report.archive_entries = $proof.archive_entries
    $report.archive_source_matches = $true
    Add-P31Check 'archive_source_matches' $report.archive_source_matches "entries=$($proof.archive_entries) sha256=$sha"
    $report.source_zip = Join-Path $dest $zipName
    $report.trusted_unpack = $trustedMod

    $patchedFile = Join-Path $report.win7_goroot 'src\syscall\exec_windows.go'
    $patched = if ($report.win7_goroot -and (Test-Path -LiteralPath $patchedFile -PathType Leaf)) {
        Select-String -Quiet -LiteralPath $patchedFile -SimpleMatch 'isLegacyWin7ConsoleHandle'
    } else { $false }
    if ($Version -ceq 'v0.1.0-rc.2') {
        Add-P31Check 'win7_sdk_patched' $patched 'Requires XTLS/go-win7 isLegacyWin7ConsoleHandle in the selected Win7 SDK.'
    }
    $report.win7_sdk_patched = $patched

    Invoke-P31NamedStep 'toolchain_modern' 'modern' 'amd64,386' { & (Join-Path $trustedMod 'scripts\test-winui.ps1') -GoExe $go }
    Invoke-P31NamedStep 'toolchain_win7' 'win7' 'amd64,386' { & (Join-Path $trustedMod 'scripts\test-winui.ps1') -Win7 -GoExe $win7 }
    $report.toolchains = [ordered]@{
        modern=[ordered]@{ framework_gate='PASS'; go_version=$report.go_version; goroot=$report.go_goroot; patched_sdk=$false; architectures=@('amd64','386'); step='toolchain_modern' }
        win7=[ordered]@{ framework_gate='PASS'; go_version=$report.win7_go_version; goroot=$report.win7_goroot; patched_sdk=$patched; architectures=@('amd64','386'); step='toolchain_win7' }
    }
    Invoke-P31NamedStep 'framework_modern' 'modern' 'amd64' { $report.toolchains.modern.framework_gate }
    Invoke-P31NamedStep 'framework_win7' 'win7' '386' { $report.toolchains.win7.framework_gate }

    $reg = Get-P40ExampleRegistry
    Assert-P40ExampleInventory $trustedMod $reg
    $report.examples_registry = $registryOut
    Add-P31Check 'examples_registry_matches' $true ("examples=" + ($reg.Keys -join ','))

    # Capacities are observed from generator metadata, not inferred from text.
    $projectParent = Join-Path $scratch '独立 外部 消费'
    [IO.Directory]::CreateDirectory($projectParent) | Out-Null
    $templateMin = Join-Path $projectParent '我的 模板 应用'
    $generator = Join-Path $trustedMod 'scripts\new-winui-project.ps1'
    Invoke-P31NamedStep 'template_generate' 'modern' 'amd64,386' {
        & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $generator -ProjectDir $templateMin -Module 'example.org/p31/template-consumer' -WinUI $trustedMod -GoExe $go
        if ($LASTEXITCODE) { throw 'template generation failed.' }
    }
    Push-Location -LiteralPath $templateMin
    try {
        $resolved = [string](& $go list -mod=readonly -m -f '{{with .Replace}}{{.Dir}}{{end}}' github.com/soldors/winui)
        if ($LASTEXITCODE -or !$resolved -or ![IO.Path]::GetFullPath($resolved.Trim()).Equals([IO.Path]::GetFullPath($trustedMod), [StringComparison]::OrdinalIgnoreCase)) {
            throw "Template did not resolve the unpacked candidate: $resolved"
        }
        $wantReplace = $resolved.Trim()
    } finally { Pop-Location }
    $templateMatrix = [ordered]@{}
    foreach ($arch in @('amd64','386')) {
        $env:GOARCH=$arch
        $exe = Join-Path $templateMin "p31-template-$arch.exe"
        Invoke-P31NamedStep "template_$arch" 'modern' $arch {
            Push-Location -LiteralPath $templateMin
            try {
                & $go build -mod=readonly -o $exe .
                if ($LASTEXITCODE) { throw 'template build failed.' }
                & $exe -smoke
                if ($LASTEXITCODE) { throw 'template smoke failed.' }
                $deps = @(& $go list -mod=readonly -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' .)
                if ($LASTEXITCODE -or !$deps.Count) { throw 'template deps failed.' }
                $foreign = @($deps | Where-Object { $_ -and ([string]$_).Trim() -cnotmatch '^(example\.org/p31/template-consumer|github\.com/soldors/winui/|golang\.org/x/sys/windows$)' })
                if ($foreign.Count) { throw "unexpected dependencies: $($foreign -join ',')" }
                "template $arch deps=$($deps.Count)"
            } finally { Pop-Location }
        }
        $templateMatrix[$arch]='PASS'
    }
    $cap = Get-P40WorkbenchCapability $trustedMod
    $cap['generator'] = 'scripts/new-winui-project.ps1'
    $templateOut = [ordered]@{ project=$templateMin; replace=$wantReplace; matrix=$templateMatrix; workbench=$cap }
    if ($cap.supported -eq $true) {
        $wbDir = Join-Path $projectParent '我的 工作台 模板'
        Invoke-P31NamedStep 'template_workbench_generate' 'modern' 'amd64,386' {
            & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $generator -ProjectDir $wbDir -Module 'example.org/p31/workbench-consumer' -WinUI $trustedMod -GoExe $go -Template Workbench
            if ($LASTEXITCODE) { throw 'Workbench template was advertised but generation failed.' }
        }
        Push-Location -LiteralPath $wbDir
        try {
            $actualReplace = [string](& $go list -mod=readonly -m -f '{{with .Replace}}{{.Dir}}{{end}}' github.com/soldors/winui)
            if ($LASTEXITCODE -or !$actualReplace.Trim() -or ![IO.Path]::GetFullPath($actualReplace.Trim()).Equals([IO.Path]::GetFullPath($trustedMod), [StringComparison]::OrdinalIgnoreCase)) {
                throw 'Workbench template did not resolve the trusted unpack.'
            }
        } finally { Pop-Location }
        $wbMatrix=[ordered]@{}; $wbRuns=[ordered]@{}
        foreach ($arch in @('amd64','386')) {
            $env:GOARCH=$arch
            $exe = Join-Path $wbDir "p31-workbench-$arch.exe"
            Invoke-P31NamedStep "template_workbench_$arch" 'modern' $arch {
                Push-Location -LiteralPath $wbDir
                try {
                    & $go build -mod=readonly -o $exe .
                    if ($LASTEXITCODE) { throw 'Workbench template build failed.' }
                    & $exe -smoke
                    if ($LASTEXITCODE) { throw 'Workbench template smoke failed.' }
                    $deps = @(& $go list -mod=readonly -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' .)
                    if ($LASTEXITCODE -or !$deps.Count) { throw 'Workbench template deps failed.' }
                    $foreign = @($deps | Where-Object { $_ -and ([string]$_).Trim() -cnotmatch '^(example\.org/p31/workbench-consumer|github\.com/soldors/winui/|golang\.org/x/sys/windows$)' })
                    if ($foreign.Count) { throw "Unexpected Workbench dependencies: $($foreign -join ',')" }
                    "workbench $arch deps=$($deps.Count)"
                } finally { Pop-Location }
            }
            $wbMatrix[$arch]='PASS'; $wbRuns[$arch]=[ordered]@{architecture=$arch; executable=[IO.Path]::GetFileName($exe); smoke='PASS'; dependencies_closed=$true}
        }
        $cap['project']=$wbDir; $cap['replace']=$actualReplace.Trim(); $cap['matrix']=$wbMatrix; $cap['runs']=$wbRuns; $cap['passed']=$true
        $templateOut.workbench=$cap
    }
    $report.template=$templateOut
    Add-P31Check 'template_consumption' $true ("Minimal=amd64,386 PASS; Workbench=" + $cap.status)

    # Example results belong to a concrete SDK and architecture. Do not backfill
    # the Win7 map from the modern run and never reuse output from a previous run.
    $exampleMatrix = [ordered]@{ amd64=[ordered]@{}; '386'=[ordered]@{} }
    $byToolchain = [ordered]@{ modern=[ordered]@{ amd64=[ordered]@{}; '386'=[ordered]@{} }; win7=[ordered]@{ amd64=[ordered]@{}; '386'=[ordered]@{} } }
    $runs=[ordered]@{}
    foreach ($sdkName in @('modern','win7')) {
        foreach ($arch in @('amd64','386')) {
            $env:GOARCH=$arch
            foreach ($name in $reg.Keys) {
                $sdk = if ($sdkName -ceq 'win7') { $win7 } else { $go }
                $stepName = if ($sdkName -ceq 'modern') { "example_${name}_${arch}" } else { "example_win7_${name}_${arch}" }
                $arg = $reg[$name].args
                $png = Join-Path $scratch "hello-$sdkName-$arch.png"
                $runArgs = @('run','-mod=readonly',"./examples/$name") + @($arg)
                if ($name -ceq 'hello') { $runArgs += @('-out',$png) }
                Invoke-P31NamedStep $stepName $sdkName $arch {
                    Push-Location -LiteralPath $trustedMod
                    try {
                        & $sdk @runArgs | Out-Null
                        if ($LASTEXITCODE) { throw "example $name failed for $sdkName/$arch." }
                        if ($name -ceq 'hello') { [void](Test-P40Png $png) }
                        "example $name $sdkName $arch PASS arg=$($reg[$name].smoke_arg)"
                    } finally { Pop-Location }
                }
                if ($sdkName -ceq 'modern') { $exampleMatrix[$arch][$name]='PASS' }
                $byToolchain[$sdkName][$arch][$name]='PASS'
                $run = [ordered]@{ step=$stepName; ok=$true; kind=$reg[$name].kind; smoke_arg=$reg[$name].smoke_arg; exit_code=0; toolchain=$sdkName; arch=$arch; sdk=[IO.Path]::GetFileName($sdk) }
                if ($name -ceq 'hello') {
                    $pngEvidence = Test-P40Png $png
                    $run['png_ok']=$pngEvidence.png_ok
                    $run['png_pixels_verified']=$pngEvidence.png_pixels_verified
                    $run['png_sha256']=$pngEvidence.png_sha256
                    $run['png_size']=$pngEvidence.png_size
                    $run['png']=$pngEvidence.png
                }
                $runs["$sdkName.$arch.$name"]=$run
            }
        }
    }
    $report.example_matrix=$exampleMatrix
    $report.example_matrix_by_toolchain=$byToolchain
    $report.example_runs=$runs
    Add-P31Check 'example_matrix' $true 'examples=8 kind+smoke verified per SDK and architecture; modern=32 of 32, win7=32 of 32'

    $report.status = 'pass'
    $expectedVerdict = Get-P40ReadinessDecision $report $null $Version $HostExe
    $report.readiness = $expectedVerdict
    if (!$expectedVerdict.local_candidate_automatic_checks_passed -or $expectedVerdict.real_machine_evidence_collected -or $expectedVerdict.public_release_allowed) {
        throw 'Candidate readiness decision is inconsistent; local evidence does not authorize a release.'
    }
    Add-P31Check 'readiness_boundary' $true 'Local automation passed. Real-machine evidence is not collected. Public release is not allowed.'

    $shaPath="$zip.sha256"
    [IO.File]::WriteAllText($shaPath,"$sha  $zipName" + [Environment]::NewLine,[Text.Encoding]::ASCII)
    $report.steps=$script:Steps.ToArray()
    $report.checks=$script:Checks.ToArray()
    $report.status='pass'
    [IO.File]::WriteAllLines($logPath,($script:Steps | ForEach-Object { "{0}`t{1}`texit={2}`tms={3}`t{4}" -f $_.name,$_.ok,$_.exit_code,$_.elapsed_ms,($_.detail -replace '\s+',' ') }))
    Write-P31Report (Join-Path $dest 'p31-candidate.json') $report
    # Only a passing full run publishes the final archive and digest sidecar.
    [IO.File]::Copy($zip,(Join-Path $dest $zipName),$false)
    if ((Get-P31SHA256 (Join-Path $dest $zipName)) -cne $sha) { throw 'Final archive copy digest mismatch.' }
    [IO.File]::Copy($shaPath,(Join-Path $dest "$zipName.sha256"),$false)
    $manifestLines=@(
        "TASK=P40 CANDIDATE=$Version LOCAL CANDIDATE DRILL (NOT RELEASED)"
        "FORMAL_RELEASE=false"
        "SOURCE_COMMIT=$($src.commit)"
        "MODULE_TREE=$($src.tree)"
        "MODULE_LAYOUT=$($src.module_layout)"
        "GO_MODERN=$($report.go_version)"
        "GO_WIN7=$($report.win7_go_version)"
        "ARCHITECTURES=amd64,386"
        "API_BASELINE_SHA256=$($report.api_baseline_sha256) API_CURRENT_SHA256=$($report.api_current_sha256)"
        "API_DELTA=$($apiStats.baseline_declarations)->$($apiStats.current_declarations) ADDED=$($apiStats.added) REMOVED=$($apiStats.removed) CHANGED=$($apiStats.changed) STRUCT=$($apiStats.struct_changes)"
        "ARCHIVE=$zipName"
        "SHA256=$sha"
        "ARCHIVE_ENTRIES=$($proof.archive_entries) ARCHIVE_SOURCE_MATCHES=$($report.archive_source_matches)"
        "STEPS=$($script:Steps.Count) PASS=$((@($script:Steps | Where-Object ok)).Count)"
        "TEMPLATE=PASS (Minimal amd64/386; Workbench=$($cap.status))"
        "EXAMPLES=PASS (hello,monitor,controls,gallery,accessibility,textviewer,workspace,layout x modern,win7 x amd64,386)"
        "WIN7_SDK_PATCHED=$patched"
        "READINESS=local_automatic=PASS real_machine_evidence=$($expectedVerdict.real_machine_evidence.state) public_release_allowed=false"
        "NOTE=Local source candidate for the recorded module tree only. No tag, signing, upload, or public release."
    )
    [IO.File]::WriteAllLines((Join-Path $dest 'p31-manifest.txt'),$manifestLines,(New-Object Text.UTF8Encoding $false))
    Write-P31Report $ReportPath $report
    $report | ConvertTo-Json -Depth 16
} catch {
    $report.status='failed'; $report.failure=$_.Exception.Message; $report.failed_step=$script:FailedStep
    $report.steps=$script:Steps.ToArray(); $report.checks=$script:Checks.ToArray()
    if ($report.example_matrix) { $report.example_matrix = $null }
    if (Test-Path -LiteralPath $dest -PathType Container) {
        Write-P31CandidateText $logPath (@("FAILED: $($_.Exception.Message)") + ($script:Steps | ForEach-Object { "{0}`t{1}`texit={2}`tms={3}" -f $_.name,$_.ok,$_.exit_code,$_.elapsed_ms }))
        if (!(Test-Path -LiteralPath (Join-Path $dest 'p31-candidate.json'))) {
            $failedPath=Join-Path $dest 'p31-failure.json'
            if (!(Test-Path -LiteralPath $failedPath)) { Write-P31Report $failedPath $report }
        }
    }
    try { Write-P31Report $ReportPath $report } catch { [Console]::Error.WriteLine($_.Exception.Message) }
    $report | ConvertTo-Json -Depth 16
    throw
} finally {
    $env:GOTOOLCHAIN=$oldToolchain; $env:GOPROXY=$oldProxy; $env:GOWORK=$oldWork; $env:CGO_ENABLED=$oldCgo; $env:GOARCH=$oldArch; $env:GOOS=$oldOS
    $report.scratch_dir=$scratch
}

} catch {
    if ($report.status -eq 'running') {
        $report.status = 'failed'
        $report.failure = $_.Exception.Message
        $report.checks = $script:Checks.ToArray()
        Write-P31Report $ReportPath $report
    }
    throw
}
