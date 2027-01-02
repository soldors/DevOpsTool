[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$ProjectDir,
    [Parameter(Mandatory)][string]$Module,
    [string]$WinUI = (Split-Path -Parent $PSScriptRoot),
    [string]$GoExe = 'go',
    [ValidateSet('Minimal', 'Workbench')][string]$Template = 'Minimal'
)
$ErrorActionPreference = 'Stop'

function Get-FullCanonicalPath {
    param([string]$Path)
    if (!$Path) { return $null }
    $full = [IO.Path]::GetFullPath($Path)
    $root = [IO.Path]::GetPathRoot($full)
    if ($full.Length -gt $root.Length) {
        $full = $full.TrimEnd([IO.Path]::DirectorySeparatorChar, [IO.Path]::AltDirectorySeparatorChar)
    }
    return $full
}

function Resolve-RealPath {
    param([string]$Path)
    $full = Get-FullCanonicalPath $Path
    $root = [IO.Path]::GetPathRoot($full)
    $parts = @($full.Substring($root.Length) -split '[\\/]+' | Where-Object { $_ })
    $cur = $root
    foreach ($part in $parts) {
        $next = Join-Path $cur $part
        $item = Get-Item -LiteralPath $next -Force -ErrorAction SilentlyContinue
        if ($null -eq $item) { $cur = $next; continue }
        $isReparse = (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0)
        if ($isReparse) {
            $target = $null
            if ($item.PSObject.Methods['ResolveLinkTarget']) {
                try { $target = $item.ResolveLinkTarget($true) } catch { $target = $null }
            }
            if ($null -eq $target -and $item.PSObject.Properties['Target'] -and $item.Target) {
                $t = $item.Target
                if ($t -is [array]) { $t = $t[0] }
                $t = [string]$t
                if ($t) {
                    $cand = if ([IO.Path]::IsPathRooted($t)) { $t } else { Join-Path (Split-Path -Parent $next) $t }
                    $target = Get-Item -LiteralPath $cand -Force -ErrorAction SilentlyContinue
                }
            }
            if ($null -eq $target) { throw "Cannot resolve reparse point safely: $next" }
            $cur = Get-FullCanonicalPath $target.FullName
        } else {
            $cur = $next
        }
    }
    return (Get-FullCanonicalPath $cur)
}

function Test-PathInsideOrEqual {
    param([string]$Child, [string]$Parent)
    $c = (Get-FullCanonicalPath $Child).ToLowerInvariant()
    $p = (Get-FullCanonicalPath $Parent).ToLowerInvariant()
    if ($c -eq $p) { return $true }
    return $c.StartsWith($p.TrimEnd('\') + '\')
}

function Get-RelativeSlashPath {
    param([string]$FromDir, [string]$ToDir)
    $f = Get-FullCanonicalPath $FromDir
    $t = Get-FullCanonicalPath $ToDir
    $fr = [IO.Path]::GetPathRoot($f)
    $tr = [IO.Path]::GetPathRoot($t)
    if ($fr.ToLowerInvariant() -ne $tr.ToLowerInvariant()) { return $null }
    $fa = @($f.Substring($fr.Length) -split '\\' | Where-Object { $_ })
    $ta = @($t.Substring($tr.Length) -split '\\' | Where-Object { $_ })
    $common = 0
    while ($common -lt $fa.Count -and $common -lt $ta.Count -and $fa[$common].ToLowerInvariant() -eq $ta[$common].ToLowerInvariant()) { $common++ }
    $out = @()
    for ($i = $common; $i -lt $fa.Count; $i++) { $out += '..' }
    for ($i = $common; $i -lt $ta.Count; $i++) { $out += $ta[$i] }
    if ($out.Count -eq 0) { return '.' }
    return ($out -join '/')
}

$go = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$srcItem = Get-Item -LiteralPath $WinUI -ErrorAction Stop
if (!$srcItem.PSIsContainer) { throw 'Expected a local WinUI module.' }
$src = Resolve-RealPath $srcItem.FullName

if ($Module -cnotmatch '\A[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*\z' -or
    $Module -match '\.(/|$)' -or $Module -eq 'github.com/soldors/winui') {
    throw 'Invalid application module name.'
}
if (!(Select-String -Quiet -LiteralPath (Join-Path $src 'go.mod') -Pattern '^module github\.com/soldors/winui$')) {
    throw 'Expected a local WinUI module.'
}

$destInput = [string]$ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ProjectDir)
if (!$destInput) { throw 'Project destination is required.' }
$destLex = Get-FullCanonicalPath $destInput
$root = [IO.Path]::GetPathRoot($destLex)
if ($destLex.Length -le $root.Length) { throw 'Project destination is invalid.' }

$lexItem = Get-Item -LiteralPath $destLex -Force -ErrorAction SilentlyContinue
if ($null -ne $lexItem -and (($lexItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0)) {
    throw 'Project destination must not be a reparse point or symlink.'
}
$dest = Resolve-RealPath $destLex
if ((Test-PathInsideOrEqual -Child $dest -Parent $src) -or (Test-PathInsideOrEqual -Child $src -Parent $dest)) {
    throw 'Choose a project directory outside WinUI.'
}

$destItem = Get-Item -LiteralPath $dest -Force -ErrorAction SilentlyContinue
$destExisted = ($null -ne $destItem)
if ($destExisted) {
    if (($destItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) {
        throw 'Project destination must not be a reparse point or symlink.'
    }
    if (!$destItem.PSIsContainer -or [IO.Directory]::GetFileSystemEntries($dest).Length -ne 0) {
        throw 'Project destination must be empty.'
    }
}

$parent = Split-Path -Parent $dest
if (!$parent) { throw 'Project destination has no parent directory.' }
$createdParents = New-Object System.Collections.Generic.List[string]
$walk = $parent
$missing = New-Object System.Collections.Generic.List[string]
while ($walk -and !(Test-Path -LiteralPath $walk -PathType Container)) {
    if (Test-Path -LiteralPath $walk) { throw 'Project parent is not a directory.' }
    $missing.Insert(0, $walk)
    $next = Split-Path -Parent $walk
    if (!$next -or $next -eq $walk) { break }
    $walk = $next
}
if (!$walk -or !(Test-Path -LiteralPath $walk -PathType Container)) { throw 'Cannot locate project parent directory.' }

$templateRoot = if ($Template -eq 'Minimal') { Join-Path $src 'templates' } else { Join-Path $src ('templates\' + $Template.ToLowerInvariant()) }
if (!(Test-Path -LiteralPath $templateRoot -PathType Container)) { throw "Missing project template: $Template" }
if ($Template -eq 'Minimal') {
    $mainTemplate = Join-Path $templateRoot 'main_windows.go.tmpl'
    if (!(Test-Path -LiteralPath $mainTemplate -PathType Leaf)) { throw 'Missing Minimal project template.' }
    $tplFiles = @(Get-Item -LiteralPath $mainTemplate)
} else {
    $tplFiles = @(Get-ChildItem -LiteralPath $templateRoot -Recurse -File -Filter '*.tmpl' | Sort-Object FullName)
    if ($tplFiles.Count -eq 0) { throw "Project template has no files: $Template" }
    $hasMain = $false
    foreach ($f in $tplFiles) { if ($f.Name -eq 'main_windows.go.tmpl') { $hasMain = $true } }
    if (!$hasMain) { throw 'Project template is missing main_windows.go.tmpl.' }
}

$stage = Join-Path $parent ('.winui-' + [guid]::NewGuid().ToString('N'))
$stageCreated = $false
$published = $false
$movedFiles = New-Object System.Collections.Generic.List[string]
$createdDirs = New-Object System.Collections.Generic.List[string]
$old = @{}
$failAfterFiles = 0
if ($env:WINUI_NEW_PROJECT_TEST_FAIL_AFTER_FILES) {
    [void][int]::TryParse([string]$env:WINUI_NEW_PROJECT_TEST_FAIL_AFTER_FILES, [ref]$failAfterFiles)
}

try {
    foreach ($name in 'GOWORK','GOTOOLCHAIN','GOPROXY','CGO_ENABLED') {
        $old[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    foreach ($p in $missing) {
        [IO.Directory]::CreateDirectory($p) | Out-Null
        $createdParents.Add($p)
    }
    New-Item -ItemType Directory -Path $stage | Out-Null
    $stageCreated = $true

    foreach ($f in $tplFiles) {
        if ($Template -eq 'Minimal') {
            $outRel = 'main_windows.go'
        } else {
            $rel = $f.FullName.Substring($templateRoot.Length).TrimStart('\', '/')
            if (!$rel.EndsWith('.tmpl')) { throw 'Template file must end in .tmpl.' }
            $outRel = $rel.Substring(0, $rel.Length - 5)
            if (!$outRel -or [IO.Path]::IsPathRooted($outRel) -or $outRel -match '(^|[\\/])\.\.([\\/]|$)') {
                throw "Unsafe template output path: $rel"
            }
            if ($outRel -ieq 'go.mod' -or $outRel -ieq 'go.sum') { throw 'Template must not provide go.mod or go.sum.' }
        }
        $target = Join-Path $stage $outRel
        $targetDir = Split-Path -Parent $target
        if ($targetDir -and !(Test-Path -LiteralPath $targetDir -PathType Container)) {
            [IO.Directory]::CreateDirectory($targetDir) | Out-Null
        }
        if (Test-Path -LiteralPath $target) { throw "Duplicate template output: $outRel" }
        [IO.File]::Copy($f.FullName, $target)
    }
    [IO.File]::Copy((Join-Path $src 'go.sum'), (Join-Path $stage 'go.sum'))

    $replaceValue = Get-RelativeSlashPath -FromDir $dest -ToDir $src
    if (!$replaceValue) { $replaceValue = $src.Replace('\', '/') }

    $env:GOWORK = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:GOPROXY = 'off'
    $env:CGO_ENABLED = '0'
    Push-Location -LiteralPath $stage
    try {
        & $go mod init $Module
        if ($LASTEXITCODE) { throw 'Invalid application module.' }
        & $go mod edit '-go=1.26.0' '-require=github.com/soldors/winui@v0.0.0' "-replace=github.com/soldors/winui=$replaceValue"
        if ($LASTEXITCODE) { throw 'Cannot link local WinUI.' }
        & $go mod tidy
        if ($LASTEXITCODE) { throw 'Offline setup failed. Check SDK and populate the module cache from WinUI/go.sum.' }
    } finally { Pop-Location }

    if ($env:WINUI_NEW_PROJECT_TEST_FAIL_STAGE -eq '1') {
        throw 'Simulated failure after staging.'
    }
    if ($env:WINUI_NEW_PROJECT_TEST_LATE_TARGET -eq '1' -and !$destExisted -and !(Test-Path -LiteralPath $dest)) {
        [IO.Directory]::CreateDirectory($dest) | Out-Null
        [IO.File]::WriteAllText((Join-Path $dest 'late-target.txt'), 'late target sentinel')
    }

    if ($destExisted) {
        $nowItem = Get-Item -LiteralPath $dest -Force -ErrorAction SilentlyContinue
        if ($null -eq $nowItem -or !$nowItem.PSIsContainer -or
            (($nowItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) -or
            [IO.Directory]::GetFileSystemEntries($dest).Length -ne 0) {
            throw 'Destination changed while generating project.'
        }
        $stageFiles = @(Get-ChildItem -LiteralPath $stage -Recurse -File | Sort-Object FullName)
        $moved = 0
        foreach ($f in $stageFiles) {
            $rel = $f.FullName.Substring($stage.Length + 1)
            $dstPath = Join-Path $dest $rel
            $dstDir = Split-Path -Parent $dstPath
            if ($dstDir -and !(Test-Path -LiteralPath $dstDir -PathType Container)) {
                $toCreate = New-Object System.Collections.Generic.List[string]
                $w = $dstDir
                while ($w -and !(Test-Path -LiteralPath $w)) {
                    $toCreate.Insert(0, $w)
                    $up = Split-Path -Parent $w
                    if (!$up -or $up -eq $w) { break }
                    $w = $up
                }
                foreach ($d in $toCreate) {
                    [IO.Directory]::CreateDirectory($d) | Out-Null
                    $createdDirs.Add($d)
                }
            }
            if (Test-Path -LiteralPath $dstPath) { throw 'Destination changed while generating project.' }
            [IO.File]::Move($f.FullName, $dstPath)
            $movedFiles.Add($dstPath)
            $moved++
            if ($failAfterFiles -gt 0 -and $moved -ge $failAfterFiles) {
                throw 'Simulated failure while publishing project files.'
            }
        }
        Remove-Item -LiteralPath $stage -Recurse -Force
        $stageCreated = $false
        $published = $true
    } else {
        if (Test-Path -LiteralPath $dest) { throw 'Destination appeared while generating project.' }
        $destParent = Split-Path -Parent $dest
        if (!$destParent -or !(Test-Path -LiteralPath $destParent -PathType Container)) {
            throw 'Project parent changed while generating project.'
        }
        if (Test-Path -LiteralPath $dest) { throw 'Destination appeared while generating project.' }
        [IO.Directory]::Move($stage, $dest)
        $stageCreated = $false
        $published = $true
    }
    Write-Output "PROJECT=$dest"
} catch {
    foreach ($f in $movedFiles) {
        if (Test-Path -LiteralPath $f) { Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue }
    }
    foreach ($d in @($createdDirs | Sort-Object { $_.Length } -Descending)) {
        if ([IO.Directory]::Exists($d)) {
            try {
                if ([IO.Directory]::GetFileSystemEntries($d).Length -eq 0) { [IO.Directory]::Delete($d) }
            } catch {}
        }
    }
    throw
} finally {
    foreach ($name in $old.Keys) { [Environment]::SetEnvironmentVariable($name, $old[$name]) }
    if ($stageCreated -and $stage -and (Test-Path -LiteralPath $stage)) {
        Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
    }
    if (!$published -and $createdParents.Count -gt 0) {
        foreach ($d in @($createdParents | Sort-Object { $_.Length } -Descending)) {
            if ([IO.Directory]::Exists($d)) {
                try {
                    if ([IO.Directory]::GetFileSystemEntries($d).Length -eq 0) { [IO.Directory]::Delete($d) }
                } catch {}
            }
        }
    }
}
