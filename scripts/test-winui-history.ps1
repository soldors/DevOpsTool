[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Revision,
    [Parameter(Mandatory)][string]$OutDir,
    [string]$GoExe = 'go',
    [string]$Win7GoExe = 'D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe',
    [switch]$Quick
)

$ErrorActionPreference = 'Stop'
$utf8NoBom = [Text.UTF8Encoding]::new($false)
$utf8Strict = [Text.UTF8Encoding]::new($false, $true)
$pwshExe = (Get-Command pwsh -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$gitExe = (Get-Command git -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$script:SourceRoot = $null
$script:QuickRoot = $null
$script:OfflineRoot = $null
$script:EnvironmentSaved = @{}

function Assert-True {
    param([bool]$Condition, [string]$Message)
    if (-not $Condition) { throw $Message }
}

function Assert-Equal {
    param([AllowNull()]$Actual, [AllowNull()]$Expected, [string]$Message)
    if ($Actual -cne $Expected) { throw "$Message (actual=$Actual expected=$Expected)" }
}

function Get-CanonicalPath {
    param([string]$Path, [string]$Base = (Get-Location).Path)
    $full = if ([IO.Path]::IsPathRooted($Path)) { [IO.Path]::GetFullPath($Path) } else { [IO.Path]::GetFullPath((Join-Path $Base $Path)) }
    $root = [IO.Path]::GetPathRoot($full)
    if ($full.Length -gt $root.Length) { $full = $full.TrimEnd([IO.Path]::DirectorySeparatorChar, [IO.Path]::AltDirectorySeparatorChar) }
    return $full
}

function Resolve-RealPath {
    param([string]$Path)
    $full = Get-CanonicalPath -Path $Path
    $root = [IO.Path]::GetPathRoot($full)
    $parts = @($full.Substring($root.Length) -split '[\\/]+' | Where-Object { $_ })
    $cur = $root
    foreach ($part in $parts) {
        $next = Join-Path $cur $part
        $item = Get-Item -LiteralPath $next -Force -ErrorAction SilentlyContinue
        if ($null -eq $item) { $cur = $next; continue }
        $isLink = $false
        try { $isLink = ($null -ne $item.LinkType) -or (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) } catch { $isLink = $false }
        if ($isLink) {
            $target = $null
            try { $target = $item.ResolveLinkTarget($true) } catch { $target = $null }
            if ($null -ne $target) { $cur = Get-CanonicalPath -Path $target.FullName } else { $cur = $next }
        } else { $cur = $next }
    }
    return (Get-CanonicalPath -Path $cur)
}

function Get-StringSha256 {
    param([AllowNull()][string]$Text)
    if ($null -eq $Text) { $Text = '' }
    return (([Security.Cryptography.SHA256]::HashData($utf8NoBom.GetBytes($Text)) | ForEach-Object { $_.ToString('x2') }) -join '')
}

function Get-FileSha256 {
    param([string]$Path)
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Invoke-ProcessText {
    param(
        [Parameter(Mandatory)][string]$FilePath,
        [string[]]$Arguments = @(),
        [string]$WorkingDirectory = $null
    )
    $psi = [Diagnostics.ProcessStartInfo]::new()
    $psi.FileName = $FilePath
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = $utf8NoBom
    $psi.StandardErrorEncoding = $utf8NoBom
    foreach ($arg in $Arguments) { [void]$psi.ArgumentList.Add([string]$arg) }
    if ($WorkingDirectory) { $psi.WorkingDirectory = $WorkingDirectory }
    $proc = [Diagnostics.Process]::new()
    $proc.StartInfo = $psi
    $outTask = $null
    $errTask = $null
    try {
        [void]$proc.Start()
        $outTask = $proc.StandardOutput.ReadToEndAsync()
        $errTask = $proc.StandardError.ReadToEndAsync()
        $proc.WaitForExit()
        $out = $outTask.GetAwaiter().GetResult()
        $err = $errTask.GetAwaiter().GetResult()
        $code = $proc.ExitCode
    } finally {
        $proc.Dispose()
    }
    return [pscustomobject]@{ Code = $code; Out = $out; Err = $err }
}

function Invoke-Git {
    param([string]$Repo, [string[]]$Arguments, [switch]$AllowFailure)
    $psi = [Diagnostics.ProcessStartInfo]::new()
    $psi.FileName = $gitExe
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = $utf8NoBom
    $psi.StandardErrorEncoding = $utf8NoBom
    [void]$psi.ArgumentList.Add('-C')
    [void]$psi.ArgumentList.Add($Repo)
    foreach ($arg in $Arguments) { [void]$psi.ArgumentList.Add([string]$arg) }
    $proc = [Diagnostics.Process]::new()
    $proc.StartInfo = $psi
    try {
        [void]$proc.Start()
        $outTask = $proc.StandardOutput.ReadToEndAsync()
        $errTask = $proc.StandardError.ReadToEndAsync()
        $proc.WaitForExit()
        $out = $outTask.GetAwaiter().GetResult()
        $err = $errTask.GetAwaiter().GetResult()
        $code = $proc.ExitCode
    } finally {
        $proc.Dispose()
    }
    if ($code -ne 0 -and -not $AllowFailure) {
        throw "git $($Arguments -join ' ') failed (exit $code): $($err.Trim())"
    }
    return [pscustomobject]@{ Code = $code; Out = $out; Err = $err }
}

function Write-Utf8File {
    param([string]$Path, [string]$Text)
    $parent = Split-Path -Parent $Path
    if ($parent -and -not [IO.Directory]::Exists($parent)) { [void][IO.Directory]::CreateDirectory($parent) }
    [IO.File]::WriteAllText($Path, $Text, $utf8NoBom)
}

function Write-BytesFile {
    param([string]$Path, [byte[]]$Bytes)
    $parent = Split-Path -Parent $Path
    if ($parent -and -not [IO.Directory]::Exists($parent)) { [void][IO.Directory]::CreateDirectory($parent) }
    [IO.File]::WriteAllBytes($Path, $Bytes)
}

function Get-DirectoryDigest {
    param([string]$Dir)
    $items = @(Get-ChildItem -LiteralPath $Dir -Recurse -Force -File |
        ForEach-Object { $_.FullName.Substring($Dir.Length + 1).Replace('\', '/') + ':' + (Get-FileSha256 -Path $_.FullName) } |
        Sort-Object)
    return Get-StringSha256 -Text ($items -join "`n")
}

function Get-SourceSnapshot {
    param([string]$Repo)
    $head = (Invoke-Git -Repo $Repo -Arguments @('rev-parse', '--verify', 'HEAD')).Out.Trim()
    $sym = Invoke-Git -Repo $Repo -Arguments @('symbolic-ref', '-q', 'HEAD') -AllowFailure
    $ref = if ($sym.Code -eq 0) { $sym.Out.Trim() } else { 'DETACHED' }
    $status = (Invoke-Git -Repo $Repo -Arguments @('status', '--porcelain')).Out
    return [pscustomobject]@{ Head = $head; Ref = $ref; StatusHash = (Get-StringSha256 -Text $status) }
}

function Remove-OwnTree {
    param([string]$Path, [string]$ExpectedParent, [string]$NamePrefix)
    if (-not $Path) { return $false }
    if (-not (Test-Path -LiteralPath $Path)) { return $true }
    $parent = Split-Path -Parent $Path
    $leaf = Split-Path -Leaf $Path
    if (-not $parent -or (Get-CanonicalPath $parent).ToLowerInvariant() -ne (Get-CanonicalPath $ExpectedParent).ToLowerInvariant()) { return $false }
    if (-not $leaf.StartsWith($NamePrefix)) { return $false }
    try { Remove-Item -LiteralPath $Path -Recurse -Force -ErrorAction Stop; return $true } catch { return $false }
}

function Invoke-SynGit {
    param([string]$Repo, [string[]]$Arguments, [string]$HooksDir, [switch]$AllowFailure)
    $all = @('-c', 'user.name=P38 Synthetic', '-c', 'user.email=p38-synthetic@example.invalid',
        '-c', 'core.autocrlf=false', '-c', 'core.safecrlf=false', '-c', 'commit.gpgsign=false',
        '-c', "core.hooksPath=$HooksDir") + $Arguments
    return Invoke-Git -Repo $Repo -Arguments $all -AllowFailure:$AllowFailure
}

function New-QuickSyntheticRepo {
    param([string]$Root, [string]$ExportScript)
    $syn = Join-Path $Root 'source repo 中文'
    $emptyHooks = Join-Path $Root 'empty-hooks'
    $emptyTemplate = Join-Path $Root 'empty-template'
    [void][IO.Directory]::CreateDirectory($syn)
    [void][IO.Directory]::CreateDirectory($emptyHooks)
    [void][IO.Directory]::CreateDirectory($emptyTemplate)
    [void](Invoke-Git -Repo $syn -Arguments @('init', '--quiet', "--template=$emptyTemplate"))
    [void](Invoke-Git -Repo $syn -Arguments @('symbolic-ref', 'HEAD', 'refs/heads/main'))
    $commit = {
        param([string]$Message)
        $r = Invoke-SynGit -Repo $syn -Arguments @('commit', '--quiet', '-m', $Message) -HooksDir $emptyHooks
        return (Invoke-Git -Repo $syn -Arguments @('rev-parse', 'HEAD')).Out.Trim()
    }
    $add = {
        param([string[]]$Paths)
        [void](Invoke-SynGit -Repo $syn -Arguments (@('add', '--') + $Paths) -HooksDir $emptyHooks)
    }
    # Copy the exporter under test into the synthetic repo so it locates this repo.
    [void][IO.Directory]::CreateDirectory((Join-Path $syn 'scripts'))
    Copy-Item -LiteralPath $ExportScript -Destination (Join-Path $syn 'scripts\export-winui-history.ps1')
    Write-Utf8File (Join-Path $syn 'README.md') "synthetic root`n"
    Write-Utf8File (Join-Path $syn 'internal\winui\a.txt') "legacy-v1`n"
    Write-BytesFile (Join-Path $syn 'internal\winui\crlf.txt') ([Text.Encoding]::UTF8.GetBytes("line1`r`nline2`r`n"))
    Write-BytesFile (Join-Path $syn 'internal\winui\binary.bin') ([byte[]](0, 1, 2, 13, 10, 255, 128, 65))
    Write-Utf8File (Join-Path $syn 'internal\winui\tool.sh') "#!/bin/sh`necho legacy`n"
    Write-Utf8File (Join-Path $syn 'internal\winui\中文 目录\空间 文件.txt') "你好，世界`n"
    [void](Invoke-SynGit -Repo $syn -Arguments @('add', '--chmod=+x', 'internal/winui/tool.sh') -HooksDir $emptyHooks)
    & $add @('README.md', 'scripts/export-winui-history.ps1')
    $c0 = & $commit 'initial legacy WinUI and exporter'

    Write-Utf8File (Join-Path $syn 'root-only.txt') "unrelated root file`n"
    & $add @('root-only.txt')
    $c1 = & $commit 'unrelated root-only change'

    Write-Utf8File (Join-Path $syn 'internal\winui\a.txt') "legacy-v2`n"
    & $add @('internal/winui/a.txt')
    $c2 = & $commit 'legacy WinUI update'

    [void][IO.Directory]::CreateDirectory((Join-Path $syn 'framework'))
    Move-Item -LiteralPath (Join-Path $syn 'internal\winui') -Destination (Join-Path $syn 'framework\winui')
    Write-Utf8File (Join-Path $syn 'framework\winui\go.mod') "module github.com/soldors/winui`n`ngo 1.26.0`n"
    Write-Utf8File (Join-Path $syn 'README.md') "root changed during module migration`n"
    & $add @('framework/winui', 'README.md')
    # Stage the deletion of internal/winui and the move.
    [void](Invoke-SynGit -Repo $syn -Arguments @('add', '-A') -HooksDir $emptyHooks)
    [void](Invoke-SynGit -Repo $syn -Arguments @('update-index', '--chmod=+x', 'framework/winui/tool.sh') -HooksDir $emptyHooks)
    $c3 = & $commit 'migrate WinUI to framework/winui module'

    [void](Invoke-SynGit -Repo $syn -Arguments @('checkout', '--quiet', '-b', 'feature') -HooksDir $emptyHooks)
    Write-Utf8File (Join-Path $syn 'framework\winui\feature.txt') "feature content`n"
    & $add @('framework/winui/feature.txt')
    $f1 = & $commit 'feature WinUI change'

    [void](Invoke-SynGit -Repo $syn -Arguments @('checkout', '--quiet', 'main') -HooksDir $emptyHooks)
    Write-Utf8File (Join-Path $syn 'root-only-two.txt') "second unrelated root file`n"
    & $add @('root-only-two.txt')
    $m1 = & $commit 'second unrelated root change'
    Write-Utf8File (Join-Path $syn 'framework\winui\go.mod') "module github.com/soldors/winui`n`ngo 1.26.0`n`n// main edit`n"
    & $add @('framework/winui/go.mod')
    $m2 = & $commit 'main module metadata edit'
    [void](Invoke-SynGit -Repo $syn -Arguments @('commit', '--quiet', '--allow-empty', '-m', 'empty module follow-up') -HooksDir $emptyHooks)
    $m3 = (Invoke-Git -Repo $syn -Arguments @('rev-parse', 'HEAD')).Out.Trim()

    [void](Invoke-SynGit -Repo $syn -Arguments @('merge', '--quiet', '--no-ff', 'feature', '-m', 'merge feature WinUI changes') -HooksDir $emptyHooks)
    $mergeFeature = (Invoke-Git -Repo $syn -Arguments @('rev-parse', 'HEAD')).Out.Trim()

    [void](Invoke-SynGit -Repo $syn -Arguments @('checkout', '--quiet', '-b', 'docs-only') -HooksDir $emptyHooks)
    Write-Utf8File (Join-Path $syn 'docs\notes.txt') "docs only`n"
    & $add @('docs/notes.txt')
    $d1 = & $commit 'docs-only branch change'
    [void](Invoke-SynGit -Repo $syn -Arguments @('checkout', '--quiet', 'main') -HooksDir $emptyHooks)
    [void](Invoke-SynGit -Repo $syn -Arguments @('merge', '--quiet', '--no-ff', 'docs-only', '-m', 'merge docs only') -HooksDir $emptyHooks)
    $mergeDocs = (Invoke-Git -Repo $syn -Arguments @('rev-parse', 'HEAD')).Out.Trim()

    Write-Utf8File (Join-Path $syn 'framework\winui\go.mod') "module github.com/soldors/winui`n`ngo 1.26.0`n`n// main edit`n`n// polish`n"
    & $add @('framework/winui/go.mod')
    $c4 = & $commit 'polish module metadata'

    Write-Utf8File (Join-Path $syn 'examples\loganalyzer\go.mod') @"
module example.org/loganalyzer

go 1.26.0

replace github.com/soldors/winui => ../../framework/winui

require github.com/soldors/winui v0.0.0-00010101000000-000000000000

require golang.org/x/sys v0.50.0 // indirect
"@
    Write-Utf8File (Join-Path $syn 'examples\loganalyzer\p37_imports_test.go') @"
package main

// Fixture mirroring the replace and ownership checks in p37_imports_test.go.
func fixtureShape() {
	_ = "replace github.com/soldors/winui => ../../framework/winui"
	// Ownership: everything created by this task lives under examples/loganalyzer.
	for _, p := range []string{root, filepath.Dir(root)} {
		if strings.HasSuffix(strings.ToLower(filepath.ToSlash(p)), "/examples/loganalyzer") || filepath.Base(p) == "examples" {
			continue
		}
		t.Errorf("module is not in the expected examples/loganalyzer tree: %s", root)
	}
}
"@
    Write-Utf8File (Join-Path $syn 'examples\loganalyzer\README.md') "# viewer fixture`nSource example at examples/loganalyzer and framework/winui.`nOld replace ../../framework/winui.`n"
    Write-Utf8File (Join-Path $syn 'examples\loganalyzer\main.go') "package main`n`nfunc main() {}`n"
    Write-Utf8File (Join-Path $syn 'examples\loganalyzer\scripts\test-loganalyzer.ps1') "Write-Output 'fixture'`n"
    Write-Utf8File (Join-Path $syn 'README.md') "root final with examples and docs`n"
    & $add @('examples/loganalyzer', 'README.md')
    $final = & $commit 'add log analyzer example at final root'

    [void](Invoke-SynGit -Repo $syn -Arguments @('checkout', '--quiet', '-b', 'bad-fixture') -HooksDir $emptyHooks)
    $badGoMod = (Get-Content -LiteralPath (Join-Path $syn 'examples\loganalyzer\go.mod') -Raw -Encoding utf8).Replace("replace github.com/soldors/winui => ../../framework/winui`n", '')
    Write-Utf8File (Join-Path $syn 'examples\loganalyzer\go.mod') $badGoMod
    & $add @('examples/loganalyzer/go.mod')
    $bad = & $commit 'bad fixture without replace target'
    [void](Invoke-SynGit -Repo $syn -Arguments @('checkout', '--quiet', 'main') -HooksDir $emptyHooks)

    return [pscustomobject]@{
        Repo = $syn
        Hooks = $emptyHooks
        C0 = $c0; C1 = $c1; C2 = $c2; C3 = $c3; F1 = $f1
        M1 = $m1; M2 = $m2; M3 = $m3; MergeFeature = $mergeFeature
        D1 = $d1; MergeDocs = $mergeDocs; C4 = $c4; Final = $final; Bad = $bad
    }
}

function Invoke-Exporter {
    param([string]$ScriptPath, [string]$Rev, [string]$Target, [string]$Cwd)
    return Invoke-ProcessText -FilePath $pwshExe -Arguments @('-NoProfile', '-File', $ScriptPath, '-Revision', $Rev, '-OutDir', $Target) -WorkingDirectory $Cwd
}

function Get-ExportedHistory {
    param([string]$Out)
    return Get-Content -LiteralPath (Join-Path $Out 'history.json') -Raw -Encoding utf8 | ConvertFrom-Json -AsHashtable
}

function Get-RepoPathNames {
    param([string]$Repo, [string]$Treeish = 'HEAD')
    $r = Invoke-Git -Repo $Repo -Arguments @('ls-tree', '-r', '--name-only', $Treeish)
    return @($r.Out -split "`r?`n" | Where-Object { $_ } | Sort-Object)
}

function Get-TreeEntries {
    param([string]$Repo, [string]$Treeish)
    return ((Invoke-Git -Repo $Repo -Arguments @('ls-tree', '-r', $Treeish)).Out -split "`r?`n" | Where-Object { $_ })
}

function Get-NewBySource {
    param($History)
    $map = @{}
    foreach ($entry in $History.export.mapping) { $map[$entry.source] = $entry.new }
    return $map
}

function Invoke-QuickTests {
    param([string]$SourceRoot, [string]$Revision, [string]$OutDir)
    $outParent = Split-Path -Parent (Get-CanonicalPath $OutDir)
    $quickParent = if ($outParent -and [IO.Directory]::Exists($outParent)) { $outParent } else { [IO.Path]::GetTempPath() }
    $quickRoot = Join-Path $quickParent ('p38 quick 历史 ' + [guid]::NewGuid().ToString('N'))
    [void][IO.Directory]::CreateDirectory($quickRoot)
    $script:QuickRoot = $quickRoot
    $exportScript = Join-Path $SourceRoot 'scripts\export-winui-history.ps1'
    Assert-True ([IO.File]::Exists($exportScript)) 'export-winui-history.ps1 missing'
    $fx = New-QuickSyntheticRepo -Root $quickRoot -ExportScript $exportScript
    $syn = $fx.Repo
    $hooks = $fx.Hooks
    $sourceBefore = Get-SourceSnapshot -Repo $syn
    $sourceExampleHashesBefore = @{}
    foreach ($file in (Get-ChildItem -LiteralPath (Join-Path $syn 'examples\loganalyzer') -Recurse -File)) {
        $rel = $file.FullName.Substring((Join-Path $syn 'examples\loganalyzer').Length + 1).Replace('\', '/')
        $sourceExampleHashesBefore[$rel] = Get-FileSha256 -Path $file.FullName
    }
    $cwd = Join-Path $quickRoot 'caller cwd'
    [void][IO.Directory]::CreateDirectory($cwd)

    $out1 = Join-Path $quickRoot 'export one'
    $out2 = Join-Path $quickRoot 'export two'
    $r1 = Invoke-Exporter -ScriptPath (Join-Path $syn 'scripts\export-winui-history.ps1') -Rev $fx.Final -Target $out1 -Cwd $cwd
    Assert-True ($r1.Code -eq 0) "first quick export failed (exit $($r1.Code)): $($r1.Err)"
    Assert-True ($r1.Out -match '(?m)^P38_EXPORT_OK ') 'first export did not print P38_EXPORT_OK'
    # A caller such as a Git hook may supply repository-local environment.
    $priorGitDir, $priorIndex = $env:GIT_DIR, $env:GIT_INDEX_FILE
    try {
        $env:GIT_DIR = Join-Path $quickRoot 'not a repository'
        $env:GIT_INDEX_FILE = Join-Path $quickRoot 'caller.index'
        $r2 = Invoke-Exporter -ScriptPath (Join-Path $syn 'scripts\export-winui-history.ps1') -Rev $fx.Final -Target $out2 -Cwd $cwd
        Assert-True (!(Test-Path -LiteralPath $env:GIT_INDEX_FILE)) 'export wrote to the caller index'
    } finally {
        $env:GIT_DIR, $env:GIT_INDEX_FILE = $priorGitDir, $priorIndex
    }
    Assert-True ($r2.Code -eq 0) "second quick export failed (exit $($r2.Code)): $($r2.Err)"

    $h1 = Get-ExportedHistory -Out $out1
    $h2 = Get-ExportedHistory -Out $out2
    $winui1 = Join-Path $out1 'WinUI'
    $viewer1 = Join-Path $out1 'WinUILogViewer'
    $winui2 = Join-Path $out2 'WinUI'
    $viewer2 = Join-Path $out2 'WinUILogViewer'
    Assert-Equal (Get-FileSha256 -Path (Join-Path $out1 'history.json')) (Get-FileSha256 -Path (Join-Path $out2 'history.json')) 'history.json must be byte-identical across repeated exports'
    Assert-Equal $h1.export.head $h2.export.head 'repeated exports must reproduce the same main commit'
    Assert-Equal (Get-DirectoryDigest -Dir $viewer1) (Get-DirectoryDigest -Dir $viewer2) 'repeated exports must reproduce identical WinUILogViewer files'
    Assert-Equal ((Get-TreeEntries -Repo $winui1 -Treeish 'HEAD') -join "`n") ((Get-TreeEntries -Repo $winui2 -Treeish 'HEAD') -join "`n") 'repeated exports must reproduce identical WinUI tree entries'

    $finalTree = (Invoke-Git -Repo $syn -Arguments @('rev-parse', ($fx.Final + ':framework/winui'))).Out.Trim()
    $headTree = (Invoke-Git -Repo $winui1 -Arguments @('rev-parse', 'HEAD^{tree}')).Out.Trim()
    Assert-Equal $headTree $finalTree 'exported WinUI HEAD tree must equal source framework/winui tree'
    Assert-True ($h1.export.head -eq (Invoke-Git -Repo $winui1 -Arguments @('rev-parse', 'HEAD')).Out.Trim()) 'history.json head mismatch'
    Assert-Equal ([int]$h1.export.kept_commit_count) 7 'synthetic history should keep 7 commits'
    Assert-Equal ([int]$h1.export.skipped_commit_count) 6 'synthetic history should skip 6 commits'
    Assert-Equal ([int]($h1.export.skipped_by_reason['unchanged_subtree'])) 5 'synthetic unchanged_subtree count'
    Assert-Equal ([int]($h1.export.skipped_by_reason['redundant_merge'])) 1 'synthetic redundant_merge count'

    $map1 = Get-NewBySource -History $h1
    $expectedKept = @($fx.C0, $fx.C2, $fx.C3, $fx.M2, $fx.F1, $fx.MergeFeature, $fx.C4) | Sort-Object
    Assert-Equal (($map1.Keys | Sort-Object) -join ',') ($expectedKept -join ',') 'kept source commit set mismatch'
    Assert-Equal $h1.export.first_source_commit $fx.C0 'first source commit mismatch'
    Assert-Equal $h1.export.last_source_commit $fx.C4 'last kept source commit mismatch'
    Assert-Equal $h1.export.source_revision_commit $fx.Final 'source revision mismatch'
    Assert-Equal $h1.export.source_revision_maps_to $map1[$fx.C4] 'source revision must map to last kept module commit'

    $rootNew = $h1.export.root_commit
    Assert-Equal $rootNew $map1[$fx.C0] 'root commit mismatch'
    $rootParents = @((Invoke-Git -Repo $winui1 -Arguments @('rev-list', '--parents', '-n', '1', $rootNew)).Out.Trim() -split ' ')
    Assert-Equal $rootParents.Count 1 'root commit must have no parent'
    $c0LegacyTree = (Invoke-Git -Repo $syn -Arguments @('rev-parse', ($fx.C0 + ':internal/winui'))).Out.Trim()
    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('rev-parse', ($rootNew + '^{tree}'))).Out.Trim()) $c0LegacyTree 'legacy root tree mismatch'
    $c2Tree = (Invoke-Git -Repo $syn -Arguments @('rev-parse', ($fx.C2 + ':internal/winui'))).Out.Trim()
    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('rev-parse', ($map1[$fx.C2] + '^{tree}'))).Out.Trim()) $c2Tree 'second legacy tree mismatch'
    $c3Tree = (Invoke-Git -Repo $syn -Arguments @('rev-parse', ($fx.C3 + ':framework/winui'))).Out.Trim()
    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('rev-parse', ($map1[$fx.C3] + '^{tree}'))).Out.Trim()) $c3Tree 'migration tree mismatch'
    Assert-Equal ([int]($h1.export.path_phases[0].kept_commits)) 2 'legacy phase count'
    Assert-Equal ([int]($h1.export.path_phases[1].kept_commits)) 5 'module phase count'
    Assert-Equal ($h1.export.path_phases[0].path) 'internal/winui' 'legacy phase path'
    Assert-Equal ($h1.export.path_phases[1].path) 'framework/winui' 'module phase path'
    Assert-Equal $h1.export.migration.first_module_source_commit $fx.C3 'migration source mismatch'

    $mergeParents = @((Invoke-Git -Repo $winui1 -Arguments @('rev-list', '--parents', '-n', '1', $map1[$fx.MergeFeature])).Out.Trim() -split ' ')
    Assert-Equal $mergeParents.Count 3 'kept feature merge must have two parents'
    Assert-Equal (($mergeParents[1..2] | Sort-Object) -join ',') ((@($map1[$fx.M2], $map1[$fx.F1]) | Sort-Object) -join ',') 'feature merge parent mapping mismatch'
    $expectedSkipped = @{}
    $expectedSkipped[$fx.C1] = 'unchanged_subtree'
    $expectedSkipped[$fx.M1] = 'unchanged_subtree'
    $expectedSkipped[$fx.M3] = 'unchanged_subtree'
    $expectedSkipped[$fx.D1] = 'unchanged_subtree'
    $expectedSkipped[$fx.MergeDocs] = 'redundant_merge'
    $expectedSkipped[$fx.Final] = 'unchanged_subtree'
    $gotSkipped = @{}
    foreach ($s in $h1.export.skipped) { $gotSkipped[$s.source] = $s.reason }
    Assert-Equal (($gotSkipped.Keys | Sort-Object) -join ',') (($expectedSkipped.Keys | Sort-Object) -join ',') 'skipped source set mismatch'
    foreach ($k in $expectedSkipped.Keys) { Assert-Equal $gotSkipped[$k] $expectedSkipped[$k] "skipped reason for $k" }
    Assert-Equal $gotSkipped[$fx.Final] 'unchanged_subtree' 'final root-only source commit must be skipped'
    Assert-True ($null -ne $gotSkipped[$fx.MergeDocs]) 'redundant docs merge must be recorded as skipped'
    $mergeDocsRec = @($h1.export.skipped | Where-Object { $_.source -eq $fx.MergeDocs })[0]
    Assert-Equal $mergeDocsRec.mapped_to_new $map1[$fx.MergeFeature] 'redundant merge should map to feature merge'

    foreach ($pair in @(@('merge source', $fx.MergeFeature, $map1[$fx.MergeFeature]), @('root source', $fx.C0, $rootNew), @('last source', $fx.C4, $map1[$fx.C4]))) {
        $fmt = '%an|%ae|%at|%cn|%ce|%ct|%s'
        $srcMeta = (Invoke-Git -Repo $syn -Arguments @('show', '-s', ('--format=' + $fmt), $pair[1])).Out.Trim()
        $dstMeta = (Invoke-Git -Repo $winui1 -Arguments @('show', '-s', ('--format=' + $fmt), $pair[2])).Out.Trim()
        Assert-Equal $dstMeta $srcMeta "author/committer metadata not preserved for $($pair[0])"
    }
    Assert-True ($h1.rules.Count -ge 7) 'history rules missing'
    Assert-True ($h1.privacy.publication_review_required -eq $true) 'privacy review flag missing'
    Assert-Equal $h1.privacy.license_status 'undetermined' 'license status must remain undetermined'
    Assert-True ($h1.unpublished -eq $true) 'unpublished flag missing'
    Assert-Equal $h1.external_consumption.status 'pending_full_test_script' 'exporter should leave external validation pending'
    Assert-True ($h1.checks.module_matches_source_tree -eq $true -and $h1.checks.fsck_full_strict -eq 'pass' -and $h1.checks.working_tree_clean -eq $true) 'history checks flags wrong'
    Assert-True ($h1.checks.remotes.Count -eq 0 -and $h1.checks.tags.Count -eq 0) 'history checks remotes/tags should be empty'
    Assert-Equal $h1.source.module_tree $finalTree 'history source module tree mismatch'

    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('status', '--porcelain')).Out.Trim()) '' 'exported WinUI working tree not clean'
    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('symbolic-ref', '--short', 'HEAD')).Out.Trim()) 'main' 'HEAD must be on main'
    Assert-Equal (((Invoke-Git -Repo $winui1 -Arguments @('branch', '--format=%(refname:short)')).Out -split "`r?`n" | Where-Object { $_ }) -join ',') 'main' 'only main branch allowed'
    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('remote')).Out.Trim()) '' 'exported repository must have no remotes'
    Assert-Equal ((Invoke-Git -Repo $winui1 -Arguments @('tag', '-l')).Out.Trim()) '' 'exported repository must have no tags'
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $winui1 '.git\objects\info\alternates'))) 'exported repository must not use alternates'
    Assert-True ((Get-Item -LiteralPath (Join-Path $winui1 '.git') -Force).PSIsContainer) '.git must be an independent directory'
    Assert-Equal ([int]((Invoke-Git -Repo $winui1 -Arguments @('fsck', '--full', '--strict', '--no-progress')).Code)) 0 'exported repository fsck failed'
    $hookFiles = @(Get-ChildItem -LiteralPath (Join-Path $winui1 '.git\hooks') -Force -File -ErrorAction SilentlyContinue)
    Assert-Equal $hookFiles.Count 0 'exported repository must not carry hooks'

    $srcNames = Get-RepoPathNames -Repo $syn -Treeish ($fx.Final + ':framework/winui')
    $dstNames = Get-RepoPathNames -Repo $winui1 -Treeish 'HEAD'
    Assert-Equal ($dstNames -join '|') ($srcNames -join '|') 'exported paths differ from source module tree'
    foreach ($unrelated in @('root-only.txt', 'root-only-two.txt', 'docs/notes.txt')) {
        Assert-True (-not ($dstNames -contains $unrelated)) "unrelated source file leaked into WinUI: $unrelated"
        $probe = Invoke-Git -Repo $winui1 -Arguments @('cat-file', '-e', ('HEAD:' + $unrelated)) -AllowFailure
        Assert-True ($probe.Code -ne 0) "unrelated source object exists in WinUI: $unrelated"
    }
    $crlfDst = [IO.File]::ReadAllBytes((Join-Path $winui1 'crlf.txt'))
    $crlfSrc = [IO.File]::ReadAllBytes((Join-Path $syn 'framework\winui\crlf.txt'))
    Assert-True ([Convert]::ToBase64String($crlfDst) -eq [Convert]::ToBase64String($crlfSrc)) 'CRLF bytes changed in exported working tree'
    Assert-True (($crlfDst -contains 13) -and ($crlfDst -contains 10)) 'CRLF line endings not present in export'
    $binDst = [IO.File]::ReadAllBytes((Join-Path $winui1 'binary.bin'))
    $binSrc = [IO.File]::ReadAllBytes((Join-Path $syn 'framework\winui\binary.bin'))
    Assert-True ([Convert]::ToBase64String($binDst) -eq [Convert]::ToBase64String($binSrc)) 'binary bytes changed in exported working tree'
    Assert-Equal (Get-Content -LiteralPath (Join-Path $winui1 '中文 目录\空间 文件.txt') -Raw -Encoding utf8) "你好，世界`n" 'unicode/space path content mismatch'
    $modeLine = (Get-TreeEntries -Repo $winui1 -Treeish 'HEAD' | Where-Object { $_ -match '\ttool\.sh$' })
    Assert-True ($modeLine -match '^100755 blob ') 'executable mode not preserved in exported tree'

    $goModOut = Get-Content -LiteralPath (Join-Path $viewer1 'go.mod') -Raw -Encoding utf8
    Assert-True ($goModOut.Contains('replace github.com/soldors/winui => ../WinUI')) 'viewer go.mod replace not rewritten'
    Assert-True (-not $goModOut.Contains('../../framework/winui')) 'viewer go.mod still contains source replace'
    $importsOut = Get-Content -LiteralPath (Join-Path $viewer1 'p37_imports_test.go') -Raw -Encoding utf8
    Assert-True ($importsOut.Contains('replace github.com/soldors/winui => ../WinUI')) 'viewer imports test replace expectation not rewritten'
    Assert-True ($importsOut.Contains('WinUILogViewer')) 'viewer imports test missing sibling directory check'
    Assert-True ($importsOut.Contains('filepath.Join(root, "..", "WinUI", "go.mod")')) 'viewer imports test missing sibling WinUI check'
    Assert-True (-not $importsOut.Contains('../../framework/winui')) 'viewer imports test still contains source replace'
    $readmeOut = Get-Content -LiteralPath (Join-Path $viewer1 'README.md') -Raw -Encoding utf8
    Assert-True ($readmeOut.Contains('WinUILogViewer') -and $readmeOut.Contains('../WinUI')) 'viewer README not synchronized'
    Assert-True (-not $readmeOut.Contains('examples/loganalyzer') -and -not $readmeOut.Contains('../../framework/winui')) 'viewer README still contains source paths'
    Assert-Equal $h1.rewrites.Count 3 'viewer rewrite record count'
    $rwByPath = @{}
    foreach ($rw in $h1.rewrites) { $rwByPath[$rw.path] = $rw }
    foreach ($rel in @('go.mod', 'p37_imports_test.go', 'README.md')) {
        $entry = $rwByPath["WinUILogViewer/$rel"]
        Assert-True ($null -ne $entry) "missing rewrite record for $rel"
        Assert-Equal $entry.before_sha256 $sourceExampleHashesBefore[$rel] "rewrite before hash mismatch for $rel"
        Assert-Equal $entry.after_sha256 (Get-FileSha256 -Path (Join-Path $viewer1 $rel)) "rewrite after hash mismatch for $rel"
        Assert-True ($entry.changes.Count -ge 1) "rewrite changes missing for $rel"
    }
    foreach ($rel in $sourceExampleHashesBefore.Keys) {
        if ($rel -in @('go.mod', 'p37_imports_test.go', 'README.md')) { continue }
        Assert-Equal (Get-FileSha256 -Path (Join-Path $viewer1 $rel)) $sourceExampleHashesBefore[$rel] "copied viewer file changed unexpectedly: $rel"
    }
    $sourceExampleNow = @{}
    foreach ($file in (Get-ChildItem -LiteralPath (Join-Path $syn 'examples\loganalyzer') -Recurse -File)) {
        $rel = $file.FullName.Substring((Join-Path $syn 'examples\loganalyzer').Length + 1).Replace('\', '/')
        $sourceExampleNow[$rel] = Get-FileSha256 -Path $file.FullName
    }
    Assert-Equal (($sourceExampleNow.GetEnumerator() | Sort-Object Name | ForEach-Object { "$($_.Name)=$($_.Value)" }) -join "`n") (($sourceExampleHashesBefore.GetEnumerator() | Sort-Object Name | ForEach-Object { "$($_.Name)=$($_.Value)" }) -join "`n") 'source example files were modified by export'

    # Conflict target: existing directory must remain untouched.
    $conflict = Join-Path $quickRoot 'existing target'
    [void][IO.Directory]::CreateDirectory($conflict)
    Write-Utf8File (Join-Path $conflict 'keep.txt') "do not overwrite`n"
    $r = Invoke-Exporter -ScriptPath (Join-Path $syn 'scripts\export-winui-history.ps1') -Rev $fx.Final -Target $conflict -Cwd $cwd
    Assert-True ($r.Code -ne 0) 'export over existing target must fail'
    Assert-True ((Get-Content -LiteralPath (Join-Path $conflict 'keep.txt') -Raw -Encoding utf8) -eq "do not overwrite`n") 'existing target content changed'
    Assert-Equal ((Get-ChildItem -LiteralPath $conflict -Force | ForEach-Object { $_.Name }) -join ',') 'keep.txt' 'existing target gained files'
    $failObj = $r.Err.Trim() | ConvertFrom-Json -AsHashtable
    Assert-Equal $failObj.status 'failed' 'conflict failure JSON status'
    Assert-True ($failObj.error -match 'exists') 'conflict failure reason missing'

    # Target inside source repository.
    $inside = Join-Path $syn 'inside-out'
    $r = Invoke-Exporter -ScriptPath (Join-Path $syn 'scripts\export-winui-history.ps1') -Rev $fx.Final -Target $inside -Cwd $cwd
    Assert-True ($r.Code -ne 0) 'export inside source repo must fail'
    Assert-True (-not (Test-Path -LiteralPath $inside)) 'inside-source target was created'
    $failObj = $r.Err.Trim() | ConvertFrom-Json -AsHashtable
    Assert-True ($failObj.error -match 'source repository|overlaps') 'inside-source failure reason missing'

    # Invalid revisions and missing subtree.
    $treeIdC2 = (Invoke-Git -Repo $syn -Arguments @('rev-parse', ($fx.C2 + ':internal/winui'))).Out.Trim()
    foreach ($case in @(
        @('short id', $fx.Final.Substring(0, 12), 'full 40'),
        @('unknown id', ('0' * 40), 'not a local commit'),
        @('tree id', $treeIdC2, 'not a local commit'),
        @('missing module subtree', $fx.C0, 'missing subtree framework/winui')
    )) {
        $target = Join-Path $quickRoot ('invalid ' + $case[0].Replace(' ', '-'))
        $r = Invoke-Exporter -ScriptPath (Join-Path $syn 'scripts\export-winui-history.ps1') -Rev $case[1] -Target $target -Cwd $cwd
        Assert-True ($r.Code -ne 0) "invalid revision case '$($case[0])' unexpectedly succeeded"
        Assert-True (-not (Test-Path -LiteralPath $target)) "invalid revision case '$($case[0])' created target"
        $fo = $r.Err.Trim() | ConvertFrom-Json -AsHashtable
        Assert-Equal $fo.status 'failed' "invalid revision case '$($case[0])' JSON status"
        Assert-True ($fo.error -match [regex]::Escape($case[2])) "invalid revision case '$($case[0])' error message missing: $($fo.error)"
    }

    # Failure after staging (bad viewer fixture) must clean staging and leave target absent.
    $badTarget = Join-Path $quickRoot 'bad rewrite target'
    $r = Invoke-Exporter -ScriptPath (Join-Path $syn 'scripts\export-winui-history.ps1') -Rev $fx.Bad -Target $badTarget -Cwd $cwd
    Assert-True ($r.Code -ne 0) 'bad viewer rewrite expected to fail'
    Assert-True (-not (Test-Path -LiteralPath $badTarget)) 'failed export created target'
    $fo = $r.Err.Trim() | ConvertFrom-Json -AsHashtable
    Assert-Equal $fo.status 'failed' 'bad rewrite failure status'
    Assert-True ($fo.stage_created -eq $true) 'bad rewrite should have created staging'
    Assert-True ($fo.stage_cleaned -eq $true) 'bad rewrite should have cleaned staging'
    Assert-True ($null -eq $fo.stage_remaining) 'bad rewrite left staging directory'
    Assert-True ($fo.error -match 'go\.mod|framework/winui') 'bad rewrite error lacks reason'
    Assert-Equal @(Get-ChildItem -LiteralPath $quickRoot -Force -Directory -Filter '.p38-winui-history-stage-*').Count 0 'staging directories left behind'

    $sourceAfter = Get-SourceSnapshot -Repo $syn
    Assert-Equal $sourceAfter.Head $sourceBefore.Head 'synthetic source HEAD changed'
    Assert-Equal $sourceAfter.Ref $sourceBefore.Ref 'synthetic source branch changed'
    Assert-Equal $sourceAfter.StatusHash $sourceBefore.StatusHash 'synthetic source worktree changed'
    $sourceExampleAfter = @{}
    foreach ($file in (Get-ChildItem -LiteralPath (Join-Path $syn 'examples\loganalyzer') -Recurse -File)) {
        $rel = $file.FullName.Substring((Join-Path $syn 'examples\loganalyzer').Length + 1).Replace('\', '/')
        $sourceExampleAfter[$rel] = Get-FileSha256 -Path $file.FullName
    }
    Assert-Equal (($sourceExampleAfter.GetEnumerator() | Sort-Object Name | ForEach-Object { "$($_.Name)=$($_.Value)" }) -join "`n") (($sourceExampleHashesBefore.GetEnumerator() | Sort-Object Name | ForEach-Object { "$($_.Name)=$($_.Value)" }) -join "`n") 'source example changed during quick tests'
}

function Test-PathEntryExists {
    param([string]$Path)
    if ([IO.File]::Exists($Path) -or [IO.Directory]::Exists($Path)) { return $true }
    return ($null -ne (Get-Item -LiteralPath $Path -Force -ErrorAction SilentlyContinue))
}

function Write-JsonFile {
    param([string]$Path, $Object)
    $json = ConvertTo-Json -InputObject $Object -Depth 40
    [IO.File]::WriteAllText($Path, $json + "`n", $utf8NoBom)
}

function Resolve-TestTool {
    param([string]$Name)
    $cmd = Get-Command $Name -CommandType Application -ErrorAction Stop | Select-Object -First 1
    return $cmd.Source
}

function Invoke-ConsumerSuite {
    param(
        [string]$ViewerDir,
        [string]$GoPath,
        [string]$ToolchainName,
        [bool]$ExpectPatchedWin7,
        [string]$ExpectedWinUI
    )
    $ver = Invoke-ProcessText -FilePath $GoPath -Arguments @('version')
    Assert-True ($ver.Code -eq 0) "cannot query Go version for $ToolchainName"
    $versionText = $ver.Out.Trim()
    if ($ExpectPatchedWin7) {
        $gr = Invoke-ProcessText -FilePath $GoPath -Arguments @('env', 'GOROOT')
        Assert-True ($gr.Code -eq 0) "cannot query GOROOT for $ToolchainName"
        $markerFile = Join-Path $gr.Out.Trim() 'src\syscall\exec_windows.go'
        Assert-True ((Select-String -LiteralPath $markerFile -SimpleMatch 'isLegacyWin7ConsoleHandle' -Quiet) -eq $true) 'Win7GoExe is not the patched SDK'
    }
    $env:GOARCH = 'amd64'
    $list = Invoke-ProcessText -FilePath $GoPath -Arguments @('list', '-mod=readonly', '-m', '-f', '{{.Dir}}', 'github.com/soldors/winui') -WorkingDirectory $ViewerDir
    if ($list.Code -ne 0) { throw "go list failed for $ToolchainName`: $($list.Err.Trim())" }
    $resolved = Resolve-RealPath -Path $list.Out.Trim()
    $expected = Resolve-RealPath -Path $ExpectedWinUI
    Assert-True ($resolved -ieq $expected) "WinUI resolved to $resolved for $ToolchainName, expected $expected"
    $script = Join-Path $ViewerDir 'scripts\test-loganalyzer.ps1'
    $proc = Invoke-ProcessText -FilePath $pwshExe -Arguments @('-NoProfile', '-File', $script, '-GoExe', $GoPath) -WorkingDirectory $ViewerDir
    if ($proc.Code -ne 0) {
        $tail = ($proc.Out + "`n" + $proc.Err)
        if ($tail.Length -gt 5000) { $tail = $tail.Substring($tail.Length - 5000) }
        throw "WinUILogViewer consumer tests failed for $ToolchainName (exit $($proc.Code)):`n$tail"
    }
    $smoke = [regex]::Matches($proc.Out, '(?m)^P37_SMOKE_PASS\s*$').Count
    $publicPass = [regex]::Matches($proc.Out, '(?m)^--- PASS: TestP37PublicImports ').Count
    $uiPass = [regex]::Matches($proc.Out, '(?m)^--- PASS: TestP37IsolatedUI ').Count
    Assert-True ($smoke -ge 2) "expected two P37_SMOKE_PASS markers for $ToolchainName, got $smoke"
    Assert-True ($publicPass -ge 2) "expected TestP37PublicImports PASS on both architectures for $ToolchainName, got $publicPass"
    Assert-True ($uiPass -ge 2) "expected TestP37IsolatedUI PASS on both architectures for $ToolchainName, got $uiPass"
    $resolvedRelative = if ($ViewerDir -like '*WinUILogViewer*') { '../WinUI' } else { '../WinUI' }
    return [ordered]@{
        name = $ToolchainName
        go_version = $versionText
        patched_win7_sdk = $ExpectPatchedWin7
        resolved_winui_relative = $resolvedRelative
        resolved_winui_matches = $true
        exit_code = 0
        architectures = @('amd64', '386')
        smoke_markers = $smoke
        p37_public_imports_passes = $publicPass
        p37_isolated_ui_passes = $uiPass
        status = 'pass'
    }
}

function Get-MappingEntry {
    param($History, [string]$SourceCommit)
    foreach ($entry in $History.export.mapping) {
        if ($entry.source -eq $SourceCommit) { return $entry }
    }
    return $null
}

function Invoke-FullChecks {
    param(
        [string]$SourceRoot,
        [string]$Revision,
        [string]$OutDir,
        [string]$ModernGo,
        [string]$Win7Go
    )
    $outFull = Get-CanonicalPath -Path $OutDir
    if (Test-PathEntryExists -Path $outFull) { throw "full validation requires a new OutDir: $outFull" }
    $parent = Split-Path -Parent $outFull
    if (-not [IO.Directory]::Exists($parent)) { throw "OutDir parent does not exist: $parent" }
    $sourceBefore = Get-SourceSnapshot -Repo $SourceRoot
    $exportScript = Join-Path $SourceRoot 'scripts\export-winui-history.ps1'
    $exp = Invoke-ProcessText -FilePath $pwshExe -Arguments @('-NoProfile', '-File', $exportScript, '-Revision', $Revision, '-OutDir', $outFull) -WorkingDirectory $SourceRoot
    if ($exp.Code -ne 0) { throw "full export failed (exit $($exp.Code)): $($exp.Err.Trim())" }
    Assert-True ($exp.Out -match '(?m)^P38_EXPORT_OK ') 'full export did not report P38_EXPORT_OK'
    Write-Output $exp.Out.Trim()

    $entries = @(Get-ChildItem -LiteralPath $outFull -Force | ForEach-Object { $_.Name } | Sort-Object)
    Assert-Equal ($entries -join '|') 'history.json|WinUI|WinUILogViewer' 'full export root entries mismatch'
    $winui = Join-Path $outFull 'WinUI'
    $viewer = Join-Path $outFull 'WinUILogViewer'
    $historyPath = Join-Path $outFull 'history.json'
    Assert-True ([IO.Directory]::Exists($winui) -and [IO.Directory]::Exists($viewer) -and [IO.File]::Exists($historyPath)) 'full export artifacts missing'
    Assert-Equal @(Get-ChildItem -LiteralPath $parent -Force -Directory -Filter '.p38-winui-history-stage-*').Count 0 'staging directory remained beside full export'

    $history = Get-ExportedHistory -Out $outFull
    Assert-Equal $history.schema 'winui.history.v1' 'history schema mismatch'
    Assert-Equal $history.source.revision $Revision 'history source revision mismatch'
    $moduleTree = (Invoke-Git -Repo $SourceRoot -Arguments @('rev-parse', ($Revision + ':framework/winui'))).Out.Trim()
    Assert-Equal $history.source.module_tree $moduleTree 'history module tree mismatch'
    Assert-Equal $history.export.head_tree $moduleTree 'history head tree mismatch'
    $repoHead = (Invoke-Git -Repo $winui -Arguments @('rev-parse', '--verify', 'HEAD')).Out.Trim()
    $repoTree = (Invoke-Git -Repo $winui -Arguments @('rev-parse', 'HEAD^{tree}')).Out.Trim()
    Assert-Equal $repoHead $history.export.head 'WinUI HEAD does not match history head'
    Assert-Equal $repoTree $moduleTree 'WinUI HEAD tree does not match source module tree'
    Assert-Equal $history.export.source_revision_maps_to $repoHead 'source revision must map to WinUI main'
    Assert-True ([int]$history.export.kept_commit_count -eq @($history.export.mapping).Count) 'mapping count mismatch'
    Assert-True ([int]$history.export.kept_commit_count -gt 1) 'history must contain real history, not one snapshot'
    Assert-True ($history.privacy.publication_review_required -eq $true -and $history.privacy.license_status -eq 'undetermined') 'privacy/license fields missing'
    Assert-True ($history.unpublished -eq $true) 'unpublished flag missing'
    Assert-Equal $history.external_consumption.status 'pending_full_test_script' 'full history should initially contain pending external validation'
    Assert-True ($history.rules.Count -ge 7) 'history rules missing'

    $oldNodes = @(
        '4f74d392583b14c1f9e892c83bfcf39e36781602',
        '3b1d60778a9b4a7ef7b09448179c048aee91deb3',
        '7257dcb4d4310ef3144a0358fda67a2a6f86b7a4'
    )
    foreach ($old in $oldNodes) {
        $entry = Get-MappingEntry -History $history -SourceCommit $old
        Assert-True ($null -ne $entry) "required historical node $old missing from mapping"
        $objType = (Invoke-Git -Repo $winui -Arguments @('cat-file', '-t', $entry.new)).Out.Trim()
        Assert-Equal $objType 'commit' "mapped object for $old is not a commit"
        $anc = Invoke-Git -Repo $winui -Arguments @('merge-base', '--is-ancestor', $entry.new, 'HEAD') -AllowFailure
        Assert-Equal ([int]$anc.Code) 0 "mapped commit for $old is not reachable from HEAD"
    }
    $rootEntry = Get-MappingEntry -History $history -SourceCommit $oldNodes[0]
    Assert-Equal $history.export.root_commit $rootEntry.new 'history root must be mapped from legacy root 4f74d392'
    $rootTree = (Invoke-Git -Repo $winui -Arguments @('rev-parse', ($rootEntry.new + '^{tree}'))).Out.Trim()
    $sourceLegacyTree = (Invoke-Git -Repo $SourceRoot -Arguments @('rev-parse', ($oldNodes[0] + ':internal/winui'))).Out.Trim()
    Assert-Equal $rootTree $sourceLegacyTree 'legacy root tree does not match source internal/winui'
    $migrationEntry = Get-MappingEntry -History $history -SourceCommit $oldNodes[2]
    $migrationTree = (Invoke-Git -Repo $winui -Arguments @('rev-parse', ($migrationEntry.new + '^{tree}'))).Out.Trim()
    $sourceMigrationTree = (Invoke-Git -Repo $SourceRoot -Arguments @('rev-parse', ($oldNodes[2] + ':framework/winui'))).Out.Trim()
    Assert-Equal $migrationTree $sourceMigrationTree 'migration tree does not match source'
    Assert-Equal $history.export.migration.first_module_source_commit $oldNodes[2] 'migration source mismatch'
    Assert-True (@($history.export.path_phases | Where-Object { $_.path -eq 'internal/winui' }).Count -eq 1) 'legacy path phase missing'
    Assert-True (@($history.export.path_phases | Where-Object { $_.path -eq 'framework/winui' }).Count -eq 1) 'module path phase missing'
    $lastEntry = Get-MappingEntry -History $history -SourceCommit $history.export.last_source_commit
    Assert-True ($null -ne $lastEntry) 'last kept source commit missing from mapping'
    $lastTree = (Invoke-Git -Repo $winui -Arguments @('rev-parse', ($lastEntry.new + '^{tree}'))).Out.Trim()
    Assert-Equal $lastTree $moduleTree 'last kept commit tree does not equal source module tree'
    $lastAnc = Invoke-Git -Repo $SourceRoot -Arguments @('merge-base', '--is-ancestor', $history.export.last_source_commit, $Revision) -AllowFailure
    Assert-Equal ([int]$lastAnc.Code) 0 'last kept source commit is not an ancestor of the requested revision'

    Assert-Equal ((Invoke-Git -Repo $winui -Arguments @('status', '--porcelain')).Out.Trim()) '' 'WinUI working tree is not clean'
    Assert-Equal ((Invoke-Git -Repo $winui -Arguments @('symbolic-ref', '--short', 'HEAD')).Out.Trim()) 'main' 'WinUI HEAD is not on main'
    Assert-Equal (((Invoke-Git -Repo $winui -Arguments @('branch', '--format=%(refname:short)')).Out -split "`r?`n" | Where-Object { $_ }) -join ',') 'main' 'WinUI must contain only main branch'
    Assert-Equal ((Invoke-Git -Repo $winui -Arguments @('remote')).Out.Trim()) '' 'WinUI must have no remotes'
    Assert-Equal ((Invoke-Git -Repo $winui -Arguments @('tag', '-l')).Out.Trim()) '' 'WinUI must have no tags'
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $winui '.git\objects\info\alternates'))) 'WinUI must not have alternates'
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $winui '.git\objects\info\http-alternates'))) 'WinUI must not have http alternates'
    $dotGit = Get-Item -LiteralPath (Join-Path $winui '.git') -Force
    Assert-True ($dotGit.PSIsContainer) 'WinUI .git is not an independent directory'
    $configText = Get-Content -LiteralPath (Join-Path $winui '.git\config') -Raw -Encoding utf8
    Assert-True ($configText -notmatch '(?m)^\s*(remote|url|worktree)\s*=') 'WinUI .git/config carries remote/worktree state'
    $hookFiles = @(Get-ChildItem -LiteralPath (Join-Path $winui '.git\hooks') -Force -File -ErrorAction SilentlyContinue)
    Assert-Equal $hookFiles.Count 0 'WinUI carries hooks'
    $fsck = Invoke-Git -Repo $winui -Arguments @('fsck', '--full', '--strict', '--no-progress')
    Assert-Equal ([int]$fsck.Code) 0 'WinUI fsck --full --strict failed'
    $gitDirOut = (Invoke-Git -Repo $winui -Arguments @('rev-parse', '--absolute-git-dir')).Out.Trim()
    Assert-Equal (Resolve-RealPath -Path $gitDirOut).ToLowerInvariant() (Resolve-RealPath -Path (Join-Path $winui '.git')).ToLowerInvariant() 'WinUI git-dir is not local .git'

    $sourceExampleHashes = @{}
    if ($sourceBefore.Head -eq $Revision) {
        foreach ($file in (Get-ChildItem -LiteralPath (Join-Path $SourceRoot 'examples\loganalyzer') -Recurse -File)) {
            $rel = $file.FullName.Substring((Join-Path $SourceRoot 'examples\loganalyzer').Length + 1).Replace('\', '/')
            $sourceExampleHashes[$rel] = Get-FileSha256 -Path $file.FullName
        }
    }
    Assert-Equal @($history.rewrites).Count 3 'viewer rewrite record count'
    $rwByPath = @{}
    foreach ($rw in $history.rewrites) { $rwByPath[$rw.path] = $rw }
    foreach ($rel in @('go.mod', 'p37_imports_test.go', 'README.md')) {
        $entry = $rwByPath["WinUILogViewer/$rel"]
        Assert-True ($null -ne $entry) "missing rewrite record for $rel"
        Assert-True ($entry.after_sha256 -ceq (Get-FileSha256 -Path (Join-Path $viewer $rel))) "rewrite after hash mismatch for $rel"
        if ($sourceExampleHashes.ContainsKey($rel)) {
            Assert-Equal $entry.before_sha256 $sourceExampleHashes[$rel] "rewrite before hash mismatch for $rel"
        }
    }
    Assert-True ((Get-Content -LiteralPath (Join-Path $viewer 'go.mod') -Raw -Encoding utf8).Contains('replace github.com/soldors/winui => ../WinUI')) 'viewer go.mod replace mismatch'
    Assert-True ((Get-Content -LiteralPath (Join-Path $viewer 'p37_imports_test.go') -Raw -Encoding utf8).Contains('WinUILogViewer')) 'viewer imports test not synchronized'

    # Consumer validation with modern SDK and Win7-patched SDK on the extracted sibling layout.
    $modernResult = Invoke-ConsumerSuite -ViewerDir $viewer -GoPath $ModernGo -ToolchainName 'modern' -ExpectPatchedWin7 $false -ExpectedWinUI $winui
    $win7Result = Invoke-ConsumerSuite -ViewerDir $viewer -GoPath $Win7Go -ToolchainName 'win7-patched' -ExpectPatchedWin7 $true -ExpectedWinUI $winui

    # Offline clone proof: clone without links/remotes, copy viewer beside it, run consumer with modern SDK.
    $offlineRoot = Join-Path ([IO.Path]::GetTempPath()) ('p38-history-offline-' + [guid]::NewGuid().ToString('N'))
    [void][IO.Directory]::CreateDirectory($offlineRoot)
    $script:OfflineRoot = $offlineRoot
    $cloneWinui = Join-Path $offlineRoot 'WinUI'
    $clone = Invoke-Git -Repo $offlineRoot -Arguments @('clone', '--no-local', '--no-hardlinks', '--quiet', $winui, $cloneWinui)
    Assert-Equal ([int]$clone.Code) 0 'offline clone failed'
    Assert-Equal ((Invoke-Git -Repo $cloneWinui -Arguments @('remote', 'remove', 'origin')).Code) 0 'cannot remove clone origin'
    Assert-Equal ((Invoke-Git -Repo $cloneWinui -Arguments @('remote')).Out.Trim()) '' 'clone still has remotes'
    Assert-True (-not (Test-Path -LiteralPath (Join-Path $cloneWinui '.git\objects\info\alternates'))) 'clone uses alternates'
    $cloneTree = (Invoke-Git -Repo $cloneWinui -Arguments @('rev-parse', 'HEAD^{tree}')).Out.Trim()
    Assert-Equal $cloneTree $moduleTree 'clone HEAD tree mismatch'
    Assert-Equal (Invoke-Git -Repo $cloneWinui -Arguments @('fsck', '--full', '--strict', '--no-progress')).Code 0 'clone fsck failed'
    $offlineViewer = Join-Path $offlineRoot 'WinUILogViewer'
    Copy-Item -LiteralPath $viewer -Destination $offlineRoot -Recurse
    Assert-True ([IO.Directory]::Exists($offlineViewer) -and [IO.File]::Exists((Join-Path $offlineViewer 'go.mod'))) 'offline clone viewer copy missing'
    $cloneConsumer = Invoke-ConsumerSuite -ViewerDir $offlineViewer -GoPath $ModernGo -ToolchainName 'modern-offline-clone' -ExpectPatchedWin7 $false -ExpectedWinUI $cloneWinui
    $cloneResult = [ordered]@{
        status = 'pass'
        go_version = $cloneConsumer.go_version
        clone_remotes_removed = $true
        clone_alternates_absent = $true
        clone_tree_matches = $true
        resolved_to_clone = $true
        architectures = @('amd64', '386')
        smoke_markers = $cloneConsumer.smoke_markers
        p37_public_imports_passes = $cloneConsumer.p37_public_imports_passes
        p37_isolated_ui_passes = $cloneConsumer.p37_isolated_ui_passes
    }

    $sourceAfter = Get-SourceSnapshot -Repo $SourceRoot
    Assert-Equal $sourceAfter.Head $sourceBefore.Head 'source HEAD changed during full validation'
    Assert-Equal $sourceAfter.Ref $sourceBefore.Ref 'source branch changed during full validation'
    Assert-Equal $sourceAfter.StatusHash $sourceBefore.StatusHash 'source worktree changed during full validation'

    $history['external_consumption'] = [ordered]@{
        status = 'pass'
        viewer_module = 'WinUILogViewer'
        replace = '../WinUI'
        resolved_winui_sibling = $true
        toolchains = @($modernResult, $win7Result)
        clone_offline = $cloneResult
    }
    $history['checks']['viewer_consumer_validation'] = 'pass'
    $history['checks']['viewer_public_imports'] = 'pass'
    $history['checks']['clone_offline_usable'] = 'pass'
    $history['checks']['source_repository_unchanged'] = $true
    $history['reproducibility']['verified_by'] = 'test-winui-history.ps1 quick repeated synthetic export and full source/tree/consumer validation'
    Write-JsonFile -Path $historyPath -Object $history
    $historyCheck = Get-ExportedHistory -Out $outFull
    Assert-Equal $historyCheck.external_consumption.status 'pass' 'history external consumption was not updated'
    Assert-True (@($historyCheck.external_consumption.toolchains).Count -eq 2) 'history toolchain results missing'
    Assert-True ($historyCheck.external_consumption.clone_offline.status -eq 'pass') 'history clone result missing'
    Assert-Equal ((Invoke-Git -Repo $winui -Arguments @('status', '--porcelain')).Out.Trim()) '' 'WinUI became dirty after validation'
    Assert-Equal ((Invoke-Git -Repo $winui -Arguments @('rev-parse', 'HEAD')).Out.Trim()) $repoHead 'WinUI HEAD changed after validation'
    Assert-Equal @(Get-ChildItem -LiteralPath $parent -Force -Directory -Filter '.p38-winui-history-stage-*').Count 0 'staging leftover after full validation'
    Write-Output "P38 full export: WinUI main=$repoHead tree=$repoTree commits=$($history.export.kept_commit_count)"
    Write-Output "P38 consumer validation: modern and win7-patched amd64/386 PASS; offline clone PASS"
}

$hopBackup = @{}
foreach ($name in 'CGO_ENABLED', 'GOWORK', 'GOOS', 'GOARCH', 'GOTOOLCHAIN', 'GOPROXY') {
    $hopBackup[$name] = [Environment]::GetEnvironmentVariable($name)
}
$exitCode = 0
$success = $false
try {
    $scriptPath = $PSCommandPath
    $scriptDir = Split-Path -Parent $scriptPath
    $sourceGuess = Split-Path -Parent $scriptDir
    $top = Invoke-Git -Repo $sourceGuess -Arguments @('rev-parse', '--show-toplevel')
    $sourceRoot = Resolve-RealPath -Path $top.Out.Trim()
    $script:SourceRoot = $sourceRoot
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOTOOLCHAIN = 'local'
    $env:GOPROXY = 'off'

    Invoke-QuickTests -SourceRoot $sourceRoot -Revision $Revision -OutDir $OutDir
    Write-Output 'P38 quick synthetic checks PASS'
    if ($Quick) {
        if ($script:QuickRoot -and [IO.Directory]::Exists($script:QuickRoot)) {
            $qp = Split-Path -Parent $script:QuickRoot
            $ok = Remove-OwnTree -Path $script:QuickRoot -ExpectedParent $qp -NamePrefix 'p38 quick 历史 '
            if (-not $ok) { Write-Output "P38 quick workspace retained: $($script:QuickRoot)" }
            $script:QuickRoot = $null
        }
        $success = $true
        Write-Output 'P38_HISTORY_PASS quick'
    } else {
        if ($script:QuickRoot -and [IO.Directory]::Exists($script:QuickRoot)) {
            $qp = Split-Path -Parent $script:QuickRoot
            $ok = Remove-OwnTree -Path $script:QuickRoot -ExpectedParent $qp -NamePrefix 'p38 quick 历史 '
            if (-not $ok) { Write-Output "P38 quick workspace retained: $($script:QuickRoot)" }
            $script:QuickRoot = $null
        }
        $modernGo = Resolve-TestTool -Name $GoExe
        $win7Go = Resolve-TestTool -Name $Win7GoExe
        Invoke-FullChecks -SourceRoot $sourceRoot -Revision $Revision -OutDir $OutDir -ModernGo $modernGo -Win7Go $win7Go
        $success = $true
        Write-Output 'P38_HISTORY_PASS full'
    }
} catch {
    $exitCode = 1
    [Console]::Error.WriteLine('P38_HISTORY_FAIL: ' + $_.Exception.Message)
    if ($_.ScriptStackTrace) { [Console]::Error.WriteLine($_.ScriptStackTrace) }
} finally {
    foreach ($name in $hopBackup.Keys) { [Environment]::SetEnvironmentVariable($name, $hopBackup[$name]) }
    if ($success -and $script:OfflineRoot -and [IO.Directory]::Exists($script:OfflineRoot)) {
        $tempParent = [IO.Path]::GetTempPath().TrimEnd('\', '/')
        $ok = Remove-OwnTree -Path $script:OfflineRoot -ExpectedParent $tempParent -NamePrefix 'p38-history-offline-'
        if (-not $ok) { Write-Output "P38 offline clone workspace retained: $($script:OfflineRoot)" }
    } elseif (-not $success) {
        if ($script:QuickRoot -and [IO.Directory]::Exists($script:QuickRoot)) { Write-Output "P38 quick workspace retained for review: $($script:QuickRoot)" }
        if ($script:OfflineRoot -and [IO.Directory]::Exists($script:OfflineRoot)) { Write-Output "P38 offline workspace retained for review: $($script:OfflineRoot)" }
    }
}
exit $exitCode
