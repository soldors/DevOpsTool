[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Revision,
    [Parameter(Mandatory)][string]$OutDir
)

$ErrorActionPreference = 'Stop'
$utf8NoBom = [Text.UTF8Encoding]::new($false)
$utf8Strict = [Text.UTF8Encoding]::new($false, $true)
$gitExe = (Get-Command git -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$scriptPath = $PSCommandPath
$scriptDir = Split-Path -Parent $scriptPath

$script:StagePath = $null
$script:StageParent = $null
$script:StageToken = $null
$script:TargetPath = $null
$script:SourceRoot = $null
$script:SourceStateBefore = $null
$script:EnvSaved = @{}
$script:StageMoved = $false

function Get-CanonicalFullPath {
    param([Parameter(Mandatory)][string]$Path, [string]$Base = (Get-Location).Path)
    if ([IO.Path]::IsPathRooted($Path)) {
        $full = [IO.Path]::GetFullPath($Path)
    } else {
        $full = [IO.Path]::GetFullPath((Join-Path $Base $Path))
    }
    $root = [IO.Path]::GetPathRoot($full)
    if ($full.Length -gt $root.Length) {
        $full = $full.TrimEnd([IO.Path]::DirectorySeparatorChar, [IO.Path]::AltDirectorySeparatorChar)
    }
    return $full
}

function Resolve-RealPath {
    param([Parameter(Mandatory)][string]$Path)
    $full = Get-CanonicalFullPath -Path $Path
    $root = [IO.Path]::GetPathRoot($full)
    $relative = $full.Substring($root.Length)
    $parts = @($relative -split '[\\/]+' | Where-Object { $_ })
    $current = $root
    foreach ($part in $parts) {
        $next = Join-Path $current $part
        $item = Get-Item -LiteralPath $next -Force -ErrorAction SilentlyContinue
        if ($null -eq $item) {
            $current = $next
            continue
        }
        $isLink = $false
        try { $isLink = ($null -ne $item.LinkType) -or (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) } catch { $isLink = $false }
        if ($isLink) {
            $target = $null
            try { $target = $item.ResolveLinkTarget($true) } catch { $target = $null }
            if ($null -ne $target) { $current = Get-CanonicalFullPath -Path $target.FullName }
            else { $current = $next }
        } else {
            $current = $next
        }
    }
    return (Get-CanonicalFullPath -Path $current)
}

function Test-PathEntryExists {
    param([Parameter(Mandatory)][string]$Path)
    if ([IO.File]::Exists($Path) -or [IO.Directory]::Exists($Path)) { return $true }
    $item = Get-Item -LiteralPath $Path -Force -ErrorAction SilentlyContinue
    return ($null -ne $item)
}

function Test-PathInsideOrEqual {
    param([Parameter(Mandatory)][string]$Child, [Parameter(Mandatory)][string]$Parent)
    $c = (Get-CanonicalFullPath -Path $Child).ToLowerInvariant()
    $p = (Get-CanonicalFullPath -Path $Parent).ToLowerInvariant()
    if ($c -eq $p) { return $true }
    $sep = [IO.Path]::DirectorySeparatorChar
    return $c.StartsWith($p.TrimEnd($sep) + $sep)
}

function Invoke-Git {
    param(
        [Parameter(Mandatory)][string]$Repo,
        [Parameter(Mandatory)][string[]]$Arguments,
        [AllowNull()][string]$StdinText = $null,
        [AllowNull()][string]$StdinFile = $null,
        [AllowNull()][string]$StdoutFile = $null,
        [switch]$AllowFailure
    )
    $psi = [Diagnostics.ProcessStartInfo]::new()
    # Inherited Git routing (e.g. a hook's GIT_DIR) must never redirect
    # operations on the new repository back into the caller's checkout.
    foreach ($key in 'GIT_DIR','GIT_COMMON_DIR','GIT_WORK_TREE','GIT_INDEX_FILE','GIT_OBJECT_DIRECTORY',
            'GIT_ALTERNATE_OBJECT_DIRECTORIES','GIT_NAMESPACE','GIT_SHALLOW_FILE','GIT_GRAFT_FILE',
            'GIT_QUARANTINE_PATH','GIT_CONFIG_PARAMETERS','GIT_CONFIG_COUNT','GIT_TEMPLATE_DIR') {
        [void]$psi.Environment.Remove($key)
    }
    $psi.Environment['GIT_NO_REPLACE_OBJECTS'] = '1'
    $psi.Environment['GIT_NO_LAZY_FETCH'] = '1'
    $psi.Environment['GIT_OPTIONAL_LOCKS'] = '0'
    $psi.FileName = $gitExe
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = $utf8NoBom
    $psi.StandardErrorEncoding = $utf8NoBom
    [void]$psi.ArgumentList.Add('-c')
    [void]$psi.ArgumentList.Add('core.hooksPath=NUL')
    [void]$psi.ArgumentList.Add('-C')
    [void]$psi.ArgumentList.Add($Repo)
    foreach ($arg in $Arguments) { [void]$psi.ArgumentList.Add([string]$arg) }
    $hasStdin = (-not [string]::IsNullOrEmpty($StdinText)) -or (-not [string]::IsNullOrEmpty($StdinFile))
    if ($hasStdin) {
        $psi.RedirectStandardInput = $true
        $psi.StandardInputEncoding = $utf8NoBom
    }
    $proc = [Diagnostics.Process]::new()
    $proc.StartInfo = $psi
    $code = -1
    $stdout = ''
    $stderr = ''
    $outStream = $null
    $stdoutTask = $null
    $errTask = $null
    try {
        [void]$proc.Start()
        $errTask = $proc.StandardError.ReadToEndAsync()
        if (-not [string]::IsNullOrEmpty($StdoutFile)) {
            $outStream = [IO.File]::Open($StdoutFile, [IO.FileMode]::Create, [IO.FileAccess]::Write, [IO.FileShare]::None)
            $stdoutTask = $proc.StandardOutput.BaseStream.CopyToAsync($outStream)
        } else {
            $stdoutTask = $proc.StandardOutput.ReadToEndAsync()
        }
        if ($hasStdin) {
            try {
                if (-not [string]::IsNullOrEmpty($StdinFile)) {
                    $inStream = [IO.File]::OpenRead($StdinFile)
                    try { $inStream.CopyTo($proc.StandardInput.BaseStream) } finally { $inStream.Dispose() }
                } else {
                    $inBytes = $utf8NoBom.GetBytes($StdinText)
                    $proc.StandardInput.BaseStream.Write($inBytes, 0, $inBytes.Length)
                    $proc.StandardInput.BaseStream.Flush()
                }
            } finally {
                $proc.StandardInput.Close()
            }
        }
        $proc.WaitForExit()
        if (-not [string]::IsNullOrEmpty($StdoutFile)) {
            $null = $stdoutTask.GetAwaiter().GetResult()
            $outStream.Dispose()
            $outStream = $null
        } else {
            $stdout = $stdoutTask.GetAwaiter().GetResult()
        }
        $stderr = $errTask.GetAwaiter().GetResult()
        $code = $proc.ExitCode
    } finally {
        if ($null -ne $outStream) { $outStream.Dispose() }
        $proc.Dispose()
    }
    if ($code -ne 0 -and -not $AllowFailure) {
        throw "git $($Arguments -join ' ') failed (exit $code): $($stderr.Trim())"
    }
    return [pscustomobject]@{ Code = $code; Output = $stdout; Error = $stderr }
}

function Get-SourceState {
    param([string]$Repo)
    $headResult = Invoke-Git -Repo $Repo -Arguments @('rev-parse', '--verify', 'HEAD')
    $symbolic = Invoke-Git -Repo $Repo -Arguments @('symbolic-ref', '-q', 'HEAD') -AllowFailure
    $ref = if ($symbolic.Code -eq 0) { $symbolic.Output.Trim() } else { 'DETACHED' }
    $status = (Invoke-Git -Repo $Repo -Arguments @('status', '--porcelain')).Output
    return [pscustomobject]@{ Head = $headResult.Output.Trim(); Ref = $ref; StatusHash = (Get-StringSha256 $status) }
}

function Get-StringSha256 {
    param([AllowNull()][string]$Text)
    if ($null -eq $Text) { $Text = '' }
    $bytes = $utf8NoBom.GetBytes($Text)
    return ([Security.Cryptography.SHA256]::HashData($bytes) | ForEach-Object { $_.ToString('x2') }) -join ''
}

function Get-FileSha256 {
    param([Parameter(Mandatory)][string]$Path)
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Write-JsonFile {
    param([Parameter(Mandatory)][string]$Path, [Parameter(Mandatory)]$Object)
    $json = ConvertTo-Json -InputObject $Object -Depth 40
    [IO.File]::WriteAllText($Path, $json + "`n", $utf8NoBom)
}

function Test-IsAncestorNode {
    param([string]$Ancestor, [string]$Node, [hashtable]$KeptParents)
    if ($Ancestor -eq $Node) { return $true }
    $stack = [Collections.Generic.Stack[string]]::new()
    $seen = [Collections.Generic.HashSet[string]]::new()
    if ($KeptParents.ContainsKey($Node)) {
        foreach ($p in $KeptParents[$Node]) { if ($seen.Add($p)) { $stack.Push($p) } }
    }
    while ($stack.Count -gt 0) {
        $x = $stack.Pop()
        if ($x -eq $Ancestor) { return $true }
        if ($KeptParents.ContainsKey($x)) {
            foreach ($p in $KeptParents[$x]) {
                if ($seen.Add($p)) { $stack.Push($p) }
            }
        }
    }
    return $false
}

function Get-PruneParents {
    param([string[]]$Parents, [hashtable]$KeptParents)
    $unique = @()
    foreach ($p in $Parents) {
        if ($p -and ($unique -notcontains $p)) { $unique += $p }
    }
    if ($unique.Count -le 1) { return $unique }
    $result = @()
    foreach ($a in $unique) {
        $redundant = $false
        foreach ($b in $unique) {
            if ($a -eq $b) { continue }
            if (Test-IsAncestorNode -Ancestor $a -Node $b -KeptParents $KeptParents) {
                $redundant = $true
                break
            }
        }
        if (-not $redundant) { $result += $a }
    }
    return $result
}

function Get-HistoryPlan {
    param([string]$Source, [string]$Rev, [string]$ModuleTree)
    $revLines = (Invoke-Git -Repo $Source -Arguments @('rev-list', '--topo-order', '--reverse', '--parents', $Rev)).Output
    $lines = @($revLines -split "`r?`n" | Where-Object { $_ })
    $commits = [Collections.Generic.List[string]]::new()
    $parents = @{}
    foreach ($line in $lines) {
        $parts = @($line -split ' ')
        $h = $parts[0]
        $commits.Add($h)
        $parents[$h] = @($parts | Select-Object -Skip 1)
    }
    if ($commits.Count -eq 0) { throw 'source revision has no ancestry' }
    $specs = [Collections.Generic.List[string]]::new()
    foreach ($h in $commits) {
        $specs.Add("${h}:framework/winui")
        $specs.Add("${h}:internal/winui")
    }
    $batch = Invoke-Git -Repo $Source -Arguments @('cat-file', '--batch-check') -StdinText ((($specs.ToArray()) -join "`n") + "`n")
    $batchLines = @($batch.Output -split "`r?`n" | Where-Object { $_ -ne '' })
    if ($batchLines.Count -ne $specs.Count) {
        throw "git cat-file --batch-check returned $($batchLines.Count) lines for $($specs.Count) specs"
    }
    $ft = @{}
    $lt = @{}
    for ($i = 0; $i -lt $commits.Count; $i++) {
        $h = $commits[$i]
        if ($batchLines[2 * $i] -match '^([0-9a-f]{40}) tree ') { $ft[$h] = $Matches[1] }
        if ($batchLines[2 * $i + 1] -match '^([0-9a-f]{40}) tree ') { $lt[$h] = $Matches[1] }
    }
    $boundary = @{}
    $keptParents = @{}
    $keptTree = @{}
    $keptPhase = @{}
    $keptOrder = [Collections.Generic.List[string]]::new()
    $skipped = [Collections.Generic.List[object]]::new()
    $skippedBy = @{}
    $treeExistsCommits = 0
    foreach ($h in $commits) {
        $mapped = @()
        $seenMapped = [Collections.Generic.HashSet[string]]::new()
        foreach ($p in $parents[$h]) {
            if ($boundary.ContainsKey($p)) {
                foreach ($b in $boundary[$p]) { if ($seenMapped.Add($b)) { $mapped += $b } }
            }
        }
        $tree = $null
        $phase = $null
        if ($ft.ContainsKey($h)) { $tree = $ft[$h]; $phase = 'framework/winui' }
        elseif ($lt.ContainsKey($h)) { $tree = $lt[$h]; $phase = 'internal/winui' }
        if ($null -eq $tree) {
            $boundary[$h] = @($mapped)
            continue
        }
        $treeExistsCommits++
        $pruned = @(Get-PruneParents -Parents $mapped -KeptParents $keptParents)
        $keep = $false
        $reason = ''
        if ($pruned.Count -eq 0) {
            $keep = $true
        } elseif ($pruned.Count -eq 1) {
            $p0 = $pruned[0]
            if ($keptTree.ContainsKey($p0) -and $keptTree[$p0] -eq $tree) {
                if ($parents[$h].Count -gt 1) { $reason = 'redundant_merge' } else { $reason = 'unchanged_subtree' }
            } else {
                $keep = $true
            }
        } else {
            $keep = $true
        }
        if ($keep) {
            $node = $h
            $keptParents[$node] = @($pruned)
            $keptTree[$node] = $tree
            $keptPhase[$node] = $phase
            $keptOrder.Add($node)
            $boundary[$h] = @($node)
        } else {
            $mappedTo = if ($pruned.Count -gt 0) { $pruned[0] } else { $null }
            $skipped.Add([ordered]@{
                source          = $h
                tree            = $tree
                path_phase      = $phase
                reason          = $reason
                mapped_to_source = $mappedTo
                parent_count    = $parents[$h].Count
            })
            $skippedBy[$h] = $reason
            $boundary[$h] = @($pruned)
        }
    }
    $mainBoundaries = @($boundary[$Rev])
    if ($mainBoundaries.Count -ne 1) {
        throw "source revision maps to $($mainBoundaries.Count) independent heads instead of one"
    }
    $mainNode = $mainBoundaries[0]
    if ($keptTree[$mainNode] -ne $ModuleTree) {
        throw "mapped head tree $($keptTree[$mainNode]) does not match source framework/winui tree $ModuleTree"
    }
    return [pscustomobject]@{
        AllCommits        = $commits.Count
        TreeExistsCommits = $treeExistsCommits
        KeptOrder         = @($keptOrder.ToArray())
        KeptParents       = $keptParents
        KeptTree          = $keptTree
        KeptPhase         = $keptPhase
        Skipped           = @($skipped.ToArray())
        MainSourceNode    = $mainNode
        FrameworkTrees    = $ft
        LegacyTrees       = $lt
    }
}

function Get-SubtreeObjectIds {
    param([string]$Source, [string[]]$Trees)
    $set = [Collections.Generic.HashSet[string]]::new()
    foreach ($tree in ($Trees | Sort-Object -Unique)) {
        [void]$set.Add($tree)
        $listing = Invoke-Git -Repo $Source -Arguments @('ls-tree', '-r', '-t', '-z', $tree)
        foreach ($entry in ($listing.Output -split "`0")) {
            if ($entry -eq '') { continue }
            $tab = $entry.IndexOf("`t")
            if ($tab -lt 0) { throw "unexpected ls-tree entry for $tree" }
            $left = $entry.Substring(0, $tab)
            $parts = @($left -split ' ')
            if ($parts.Count -ne 3) { throw "unexpected ls-tree entry header: $left" }
            $mode = $parts[0]
            $type = $parts[1]
            $oid = $parts[2]
            if ($type -eq 'commit' -or $mode -eq '160000') {
                throw "gitlink entries are not supported in selected subtree: $left"
            }
            if ($type -ne 'blob' -and $type -ne 'tree') {
                throw "unsupported object type $type in selected subtree"
            }
            [void]$set.Add($oid)
        }
    }
    return @($set | Sort-Object)
}

function Get-CommitMetadata {
    param([string]$Source, [string]$Commit, [string]$WorkDir)
    $rawFile = Join-Path $WorkDir ("commit-" + [guid]::NewGuid().ToString('N') + ".raw")
    [void](Invoke-Git -Repo $Source -Arguments @('cat-file', 'commit', $Commit) -StdoutFile $rawFile)
    $bytes = [IO.File]::ReadAllBytes($rawFile)
    Remove-Item -LiteralPath $rawFile -Force
    $sep = -1
    for ($i = 0; $i -lt $bytes.Length - 1; $i++) {
        if ($bytes[$i] -eq 10 -and $bytes[$i + 1] -eq 10) { $sep = $i; break }
    }
    if ($sep -lt 0) { throw "commit $Commit has no header separator" }
    $headerText = $utf8Strict.GetString($bytes, 0, $sep)
    $messageBytes = [byte[]]::new($bytes.Length - ($sep + 2))
    [Array]::Copy($bytes, $sep + 2, $messageBytes, 0, $messageBytes.Length)
    $meta = @{}
    foreach ($line in ($headerText -split "`n")) {
        if ($line.EndsWith("`r")) { $line = $line.Substring(0, $line.Length - 1) }
        if ($line.StartsWith('author ')) { $meta['author'] = $line.Substring(7) }
        elseif ($line.StartsWith('committer ')) { $meta['committer'] = $line.Substring(10) }
    }
    foreach ($role in @('author', 'committer')) {
        if (-not $meta.ContainsKey($role)) { throw "commit $Commit is missing $role header" }
        $value = $meta[$role]
        if ($value -notmatch '^(.*) <([^<>]*)> ([0-9]+) ([+-][0-9]{4})$') {
            throw "cannot parse $role header of commit $Commit"
        }
        $name = $Matches[1]
        $email = $Matches[2]
        $unix = [int64]$Matches[3]
        $tz = $Matches[4]
        $sign = if ($tz.StartsWith('-')) { -1 } else { 1 }
        $hh = [int]$tz.Substring(1, 2)
        $mm = [int]$tz.Substring(3, 2)
        $offset = [TimeSpan]::FromMinutes($sign * ($hh * 60 + $mm))
        $iso = [DateTimeOffset]::FromUnixTimeSeconds($unix).ToOffset($offset).ToString('o')
        $meta[$role] = [ordered]@{
            name = $name
            email = $email
            unix = $unix
            tz = $tz
            iso = $iso
        }
    }
    $messageText = $utf8Strict.GetString($messageBytes)
    $subject = ($messageText -split "`n", 2)[0].TrimEnd("`r")
    $msgFile = Join-Path $WorkDir ("msg-" + [guid]::NewGuid().ToString('N') + ".txt")
    [IO.File]::WriteAllBytes($msgFile, $messageBytes)
    return [pscustomobject]@{
        Author = $meta['author']
        Committer = $meta['committer']
        Subject = $subject
        MessageFile = $msgFile
        MessageSha256 = (([Security.Cryptography.SHA256]::HashData($messageBytes) | ForEach-Object { $_.ToString('x2') }) -join '')
    }
}

function Invoke-TextRewrite {
    param(
        [Parameter(Mandatory)][string]$Path,
        [Parameter(Mandatory)][string]$RelativePath,
        [Parameter(Mandatory)][string]$SourceRelativePath,
        [Parameter(Mandatory)][scriptblock]$Transform
    )
    $beforeHash = Get-FileSha256 -Path $Path
    $bytes = [IO.File]::ReadAllBytes($Path)
    $text = $utf8Strict.GetString($bytes)
    $result = & $Transform $text
    if ($null -eq $result -or $null -eq $result.Text) { throw "rewrite returned no text for $RelativePath" }
    [IO.File]::WriteAllText($Path, $result.Text, $utf8NoBom)
    $afterHash = Get-FileSha256 -Path $Path
    return [ordered]@{
        path = $RelativePath
        source = $SourceRelativePath
        reason = $result.Reason
        before_sha256 = $beforeHash
        after_sha256 = $afterHash
        changes = @($result.Changes)
    }
}

function Copy-ViewerTree {
    param([string]$Source, [string]$Rev, [string]$Dest, [string]$StageWork)
    $treeSpec = "${Rev}:examples/loganalyzer"
    $listing = Invoke-Git -Repo $Source -Arguments @('ls-tree', '-r', '-z', $treeSpec)
    $count = 0
    foreach ($entry in ($listing.Output -split "`0")) {
        if ($entry -eq '') { continue }
        $tab = $entry.IndexOf("`t")
        if ($tab -lt 0) { throw 'unexpected examples/loganalyzer ls-tree entry' }
        $meta = @($entry.Substring(0, $tab) -split ' ')
        $relPath = $entry.Substring($tab + 1)
        if ($meta.Count -ne 3) { throw 'unexpected examples/loganalyzer ls-tree header' }
        $mode = $meta[0]
        $type = $meta[1]
        $oid = $meta[2]
        if ($type -ne 'blob') { throw "unsupported non-blob entry in examples/loganalyzer: $relPath" }
        if ($mode -ne '100644' -and $mode -ne '100755') {
            throw "unsupported file mode $mode for examples/loganalyzer/$relPath"
        }
        if ($relPath.StartsWith('/') -or $relPath -match '(^|[\\/])\.\.([\\/]|$)') {
            throw "unsafe path in examples/loganalyzer: $relPath"
        }
        $destPath = Join-Path $Dest ($relPath -replace '/', [IO.Path]::DirectorySeparatorChar)
        $parentDir = Split-Path -Parent $destPath
        if (-not [IO.Directory]::Exists($parentDir)) { [void][IO.Directory]::CreateDirectory($parentDir) }
        [void](Invoke-Git -Repo $Source -Arguments @('cat-file', 'blob', $oid) -StdoutFile $destPath)
        $count++
    }
    return $count
}

function Get-SafeStageCleanup {
    param([string]$Stage, [string]$ParentReal, [string]$Token)
    if (-not $Stage -or -not $ParentReal -or -not $Token) { return $false }
    if (-not (Test-PathInsideOrEqual -Child $Stage -Parent $ParentReal)) { return $false }
    $leaf = Split-Path -Leaf $Stage
    if (-not $leaf.StartsWith('.p38-winui-history-stage-')) { return $false }
    $marker = Join-Path $Stage '.p38-export-owner.json'
    if (-not [IO.File]::Exists($marker)) { return $false }
    try {
        $obj = Get-Content -LiteralPath $marker -Raw -Encoding utf8 | ConvertFrom-Json
        if ($obj.token -ne $Token) { return $false }
        if (-not (Test-PathInsideOrEqual -Child $Stage -Parent $ParentReal)) { return $false }
        Remove-Item -LiteralPath $Stage -Recurse -Force -ErrorAction Stop
        return $true
    } catch {
        return $false
    }
}

function Invoke-ExportMain {
    $sourceGuess = Split-Path -Parent $scriptDir
    if (-not (Test-Path -LiteralPath $sourceGuess -PathType Container)) { throw 'script must live under <repo>/scripts' }
    $top = Invoke-Git -Repo $sourceGuess -Arguments @('rev-parse', '--show-toplevel')
    $source = Resolve-RealPath -Path $top.Output.Trim()
    $script:SourceRoot = $source
    if ((Invoke-Git -Repo $source -Arguments @('rev-parse', '--is-shallow-repository')).Output.Trim() -ne 'false') {
        throw 'A full source repository is required to export history.'
    }
    $script:SourceStateBefore = Get-SourceState -Repo $source

    if ($Revision -notmatch '^[0-9a-fA-F]{40}$') {
        throw 'Revision must be a full 40-hexadecimal commit ID'
    }
    $revLower = $Revision.ToLowerInvariant()
    $type = (Invoke-Git -Repo $source -Arguments @('cat-file', '-t', $revLower) -AllowFailure)
    if ($type.Code -ne 0 -or $type.Output.Trim() -ne 'commit') {
        throw "Revision $Revision is not a local commit object"
    }
    $resolved = (Invoke-Git -Repo $source -Arguments @('rev-parse', '--verify', "$revLower^{commit}")).Output.Trim()
    if ($resolved -cne $revLower) { throw "Revision $Revision does not resolve to exactly itself" }

    $moduleTreeRes = Invoke-Git -Repo $source -Arguments @('rev-parse', '--verify', ($revLower + ':framework/winui')) -AllowFailure
    if ($moduleTreeRes.Code -ne 0 -or -not $moduleTreeRes.Output.Trim()) {
        throw "Revision $Revision is missing subtree framework/winui"
    }
    $moduleTree = $moduleTreeRes.Output.Trim()
    if ((Invoke-Git -Repo $source -Arguments @('cat-file', '-t', $moduleTree)).Output.Trim() -ne 'tree') {
        throw 'framework/winui is not a tree'
    }
    $viewerTreeRes = Invoke-Git -Repo $source -Arguments @('rev-parse', '--verify', ($revLower + ':examples/loganalyzer')) -AllowFailure
    if ($viewerTreeRes.Code -ne 0 -or -not $viewerTreeRes.Output.Trim()) {
        throw "Revision $Revision is missing subtree examples/loganalyzer"
    }
    $viewerTree = $viewerTreeRes.Output.Trim()
    if ((Invoke-Git -Repo $source -Arguments @('cat-file', '-t', $viewerTree)).Output.Trim() -ne 'tree') {
        throw 'examples/loganalyzer is not a tree'
    }

    $outFull = Get-CanonicalFullPath -Path $OutDir
    $root = [IO.Path]::GetPathRoot($outFull)
    if ($outFull.Length -le $root.Length -or -not (Split-Path -Leaf $outFull)) {
        throw 'OutDir must name a new directory below a filesystem root'
    }
    if (Test-PathEntryExists -Path $outFull) {
        throw "OutDir already exists: $outFull"
    }
    $parent = Split-Path -Parent $outFull
    if (-not [IO.Directory]::Exists($parent)) {
        throw "OutDir parent directory does not exist: $parent"
    }
    $parentReal = Resolve-RealPath -Path $parent
    $leaf = Split-Path -Leaf $outFull
    $targetReal = Join-Path $parentReal $leaf
    if (Test-PathEntryExists -Path $targetReal) {
        throw "OutDir already exists after resolving parent path: $targetReal"
    }
    if ((Test-PathInsideOrEqual -Child $targetReal -Parent $source) -or
        (Test-PathInsideOrEqual -Child $source -Parent $targetReal)) {
        throw 'OutDir is inside the source repository or overlaps it'
    }

    $script:TargetPath = $targetReal
    $script:StageParent = $parentReal
    $script:StageToken = [guid]::NewGuid().ToString('N')
    $stage = Join-Path $parentReal ('.p38-winui-history-stage-' + $script:StageToken)
    if (Test-PathEntryExists -Path $stage) { throw "temporary staging path already exists: $stage" }
    [void][IO.Directory]::CreateDirectory($stage)
    $script:StagePath = $stage
    $marker = Join-Path $stage '.p38-export-owner.json'
    Write-JsonFile -Path $marker -Object ([ordered]@{
        token = $script:StageToken
        target = $targetReal
        revision = $revLower
    })

    $work = Join-Path $stage '.p38-work'
    [void][IO.Directory]::CreateDirectory($work)
    $repoPath = Join-Path $stage 'WinUI'
    $viewerPath = Join-Path $stage 'WinUILogViewer'

    $plan = Get-HistoryPlan -Source $source -Rev $revLower -ModuleTree $moduleTree
    $keptOrder = @($plan.KeptOrder)
    $treesUsed = @($keptOrder | ForEach-Object { $plan.KeptTree[$_] } | Sort-Object -Unique)

    $objects = @(Get-SubtreeObjectIds -Source $source -Trees $treesUsed)
    if ($objects.Count -eq 0) { throw 'no objects found in selected subtree histories' }
    $oidsFile = Join-Path $work 'selected-objects.txt'
    [IO.File]::WriteAllText($oidsFile, (($objects -join "`n") + "`n"), $utf8NoBom)
    $packStreamFile = Join-Path $work 'selected-objects.pack'
    [void](Invoke-Git -Repo $source -Arguments @('pack-objects', '--stdout', '--quiet') -StdinFile $oidsFile -StdoutFile $packStreamFile)
    if (-not [IO.File]::Exists($packStreamFile) -or (Get-Item -LiteralPath $packStreamFile).Length -le 0) {
        throw 'git pack-objects --stdout did not produce a pack file'
    }

    [void][IO.Directory]::CreateDirectory($repoPath)
    $emptyTemplate = Join-Path $work 'empty-template'
    [void][IO.Directory]::CreateDirectory($emptyTemplate)
    $init = Invoke-Git -Repo $repoPath -Arguments @('init', '--quiet', "--template=$emptyTemplate")
    $gitDir = (Invoke-Git -Repo $repoPath -Arguments @('rev-parse','--absolute-git-dir')).Output.Trim()
    if ((Resolve-RealPath $gitDir) -ine (Join-Path $repoPath '.git')) { throw 'Unexpected repository location after init' }
    [void](Invoke-Git -Repo $repoPath -Arguments @('symbolic-ref', 'HEAD', 'refs/heads/main'))
    $indexPackOutput = (Invoke-Git -Repo $repoPath -Arguments @('index-pack', '--stdin') -StdinFile $packStreamFile).Output.Trim()
    if ($indexPackOutput -notmatch '(?:^|\s)([0-9a-f]{40})\s*$') {
        throw "git index-pack returned unexpected output: $indexPackOutput"
    }
    $packHash = $Matches[1]

    $newBySource = @{}
    $metadataBySource = @{}
    foreach ($node in $keptOrder) {
        $meta = Get-CommitMetadata -Source $source -Commit $node -WorkDir $work
        $metadataBySource[$node] = $meta
        $newParents = @()
        foreach ($p in $plan.KeptParents[$node]) {
            if (-not $newBySource.ContainsKey($p)) { throw "internal parent ordering error for $node" }
            $newParents += $newBySource[$p]
        }
        $argsList = @('-c', 'commit.gpgsign=false', 'commit-tree', $plan.KeptTree[$node])
        foreach ($np in $newParents) { $argsList += @('-p', $np) }
        $argsList += @('-F', $meta.MessageFile)
        $oldAuthorName = [Environment]::GetEnvironmentVariable('GIT_AUTHOR_NAME')
        $oldAuthorEmail = [Environment]::GetEnvironmentVariable('GIT_AUTHOR_EMAIL')
        $oldAuthorDate = [Environment]::GetEnvironmentVariable('GIT_AUTHOR_DATE')
        $oldCommitterName = [Environment]::GetEnvironmentVariable('GIT_COMMITTER_NAME')
        $oldCommitterEmail = [Environment]::GetEnvironmentVariable('GIT_COMMITTER_EMAIL')
        $oldCommitterDate = [Environment]::GetEnvironmentVariable('GIT_COMMITTER_DATE')
        try {
            $env:GIT_AUTHOR_NAME = $meta.Author.name
            $env:GIT_AUTHOR_EMAIL = $meta.Author.email
            $env:GIT_AUTHOR_DATE = "@$($meta.Author.unix) $($meta.Author.tz)"
            $env:GIT_COMMITTER_NAME = $meta.Committer.name
            $env:GIT_COMMITTER_EMAIL = $meta.Committer.email
            $env:GIT_COMMITTER_DATE = "@$($meta.Committer.unix) $($meta.Committer.tz)"
            $newHash = (Invoke-Git -Repo $repoPath -Arguments $argsList).Output.Trim()
        } finally {
            [Environment]::SetEnvironmentVariable('GIT_AUTHOR_NAME', $oldAuthorName)
            [Environment]::SetEnvironmentVariable('GIT_AUTHOR_EMAIL', $oldAuthorEmail)
            [Environment]::SetEnvironmentVariable('GIT_AUTHOR_DATE', $oldAuthorDate)
            [Environment]::SetEnvironmentVariable('GIT_COMMITTER_NAME', $oldCommitterName)
            [Environment]::SetEnvironmentVariable('GIT_COMMITTER_EMAIL', $oldCommitterEmail)
            [Environment]::SetEnvironmentVariable('GIT_COMMITTER_DATE', $oldCommitterDate)
        }
        if ($newHash -notmatch '^[0-9a-f]{40}$') { throw "git commit-tree returned invalid object id for $node" }
        $newBySource[$node] = $newHash
    }
    $mainNew = $newBySource[$plan.MainSourceNode]
    [void](Invoke-Git -Repo $repoPath -Arguments @('update-ref', 'refs/heads/main', $mainNew))
    [void](Invoke-Git -Repo $repoPath -Arguments @('-c', 'core.autocrlf=false', '-c', 'core.eol=lf', '-c', 'core.safecrlf=false', 'read-tree', '--reset', '-u', 'main'))

    $repoHead = (Invoke-Git -Repo $repoPath -Arguments @('rev-parse', '--verify', 'HEAD')).Output.Trim()
    if ($repoHead -cne $mainNew) { throw 'repository HEAD does not match rebuilt main' }
    $headTree = (Invoke-Git -Repo $repoPath -Arguments @('rev-parse', '--verify', 'HEAD^{tree}')).Output.Trim()
    if ($headTree -cne $moduleTree) { throw "rebuilt HEAD tree $headTree does not match source module tree $moduleTree" }
    $status = (Invoke-Git -Repo $repoPath -Arguments @('status', '--porcelain')).Output
    if ($status.Trim()) { throw 'rebuilt repository working tree is not clean' }
    $branches = @((Invoke-Git -Repo $repoPath -Arguments @('for-each-ref', '--format=%(refname:short)', 'refs/heads')).Output -split "`r?`n" | Where-Object { $_ })
    if ($branches.Count -ne 1 -or $branches[0] -cne 'main') { throw "unexpected branches: $($branches -join ',')" }
    $remotes = @((Invoke-Git -Repo $repoPath -Arguments @('remote')).Output -split "`r?`n" | Where-Object { $_ })
    if ($remotes.Count -ne 0) { throw 'rebuilt repository has remotes' }
    $tags = @((Invoke-Git -Repo $repoPath -Arguments @('tag', '-l')).Output -split "`r?`n" | Where-Object { $_ })
    if ($tags.Count -ne 0) { throw 'rebuilt repository has tags' }
    if (Test-Path -LiteralPath (Join-Path $repoPath '.git\objects\info\alternates')) {
        throw 'rebuilt repository has an alternates file'
    }
    $gitDirItem = Get-Item -LiteralPath (Join-Path $repoPath '.git') -Force
    if (-not $gitDirItem.PSIsContainer) { throw 'rebuilt .git is not an independent directory' }
    $null = Invoke-Git -Repo $repoPath -Arguments @('fsck', '--full', '--strict')

    [void][IO.Directory]::CreateDirectory($viewerPath)
    $copiedViewerFiles = Copy-ViewerTree -Source $source -Rev $revLower -Dest $viewerPath -StageWork $work
    $rewrites = [Collections.Generic.List[object]]::new()

    $goModPath = Join-Path $viewerPath 'go.mod'
    if (-not [IO.File]::Exists($goModPath)) { throw 'examples/loganalyzer/go.mod is missing' }
    $rw = Invoke-TextRewrite -Path $goModPath -RelativePath 'WinUILogViewer/go.mod' -SourceRelativePath 'examples/loganalyzer/go.mod' -Transform {
        param($text)
        $old = '../../framework/winui'
        $new = '../WinUI'
        $count = ([regex]::Matches($text, [regex]::Escape($old))).Count
        if ($count -lt 1) { throw 'go.mod does not contain expected ../../framework/winui replace target' }
        $changed = $text.Replace($old, $new)
        if ($changed -notmatch '(?m)^replace github\.com/soldors/winui => \.\./WinUI\s*$') {
            throw 'go.mod did not rewrite to ../WinUI replace target'
        }
        return @{ Text = $changed; Reason = 'Point sibling WinUI replace at ../WinUI'; Changes = @([ordered]@{ description = '../../framework/winui -> ../WinUI'; count = $count }) }
    }
    $rewrites.Add($rw)

    $importsPath = Join-Path $viewerPath 'p37_imports_test.go'
    if (-not [IO.File]::Exists($importsPath)) { throw 'examples/loganalyzer/p37_imports_test.go is missing' }
    $rw = Invoke-TextRewrite -Path $importsPath -RelativePath 'WinUILogViewer/p37_imports_test.go' -SourceRelativePath 'examples/loganalyzer/p37_imports_test.go' -Transform {
        param($text)
        $countTarget = ([regex]::Matches($text, [regex]::Escape('../../framework/winui'))).Count
        if ($countTarget -lt 1) { throw 'p37_imports_test.go does not check ../../framework/winui' }
        $changed = $text.Replace('../../framework/winui', '../WinUI')
        $pattern = '(?s)\t// Ownership: everything created by this task lives under examples/loganalyzer\..*?t\.Errorf\("module is not in the expected examples/loganalyzer tree: %s", root\)\r?\n\t\}'
        $matches = [regex]::Matches($changed, $pattern)
        if ($matches.Count -ne 1) { throw "p37_imports_test.go ownership block not found exactly once (found $($matches.Count))" }
        $replacement = @(
            "`t// Extracted layout: WinUILogViewer is a sibling of WinUI."
            "`tif filepath.Base(root) != `"WinUILogViewer`" {"
            "`t`tt.Errorf(`"module is not in the expected WinUILogViewer directory: %s`", root)"
            "`t}"
            "`tif _, err := os.Stat(filepath.Join(root, `"..`", `"WinUI`", `"go.mod`")); err != nil {"
            "`t`tt.Errorf(`"sibling WinUI module is missing: %v`", err)"
            "`t}"
        ) -join "`n"
        $changed = [regex]::Replace($changed, $pattern, $replacement, 1)
        if ($changed -notmatch 'replace github\.com/soldors/winui => \.\./WinUI') {
            throw 'p37_imports_test.go did not rewrite its replace expectation'
        }
        return @{
            Text = $changed
            Reason = 'Keep public import, replace, no-go.work and module location checks valid for the extracted sibling layout'
            Changes = @(
                [ordered]@{ description = '../../framework/winui -> ../WinUI in replace expectation'; count = $countTarget },
                [ordered]@{ description = 'ownership check adapted to WinUILogViewer beside ../WinUI'; count = 1 }
            )
        }
    }
    $rewrites.Add($rw)

    $readmePath = Join-Path $viewerPath 'README.md'
    if (-not [IO.File]::Exists($readmePath)) { throw 'examples/loganalyzer/README.md is missing' }
    $rw = Invoke-TextRewrite -Path $readmePath -RelativePath 'WinUILogViewer/README.md' -SourceRelativePath 'examples/loganalyzer/README.md' -Transform {
        param($text)
        $changes = [Collections.Generic.List[object]]::new()
        $changed = $text
        $specialOld = "``internal/settings/``、``scripts/test-loganalyzer.ps1``；没有修改根仓、``framework/winui``、`n  OpsTool 或其他任务工作树，也没有提交构建产物或用户配置。"
        $specialNew = "``internal/settings/``、``scripts/test-loganalyzer.ps1``；本副本由导出工具从源仓示例生成，只把 ``replace`` 指向并列的 ``../WinUI``，`n  源示例保持不变，也没有提交构建产物或用户配置。"
        if ($changed.Contains($specialOld)) {
            $changed = $changed.Replace($specialOld, $specialNew)
            $changes.Add([ordered]@{ description = 'explain extracted WinUILogViewer sibling layout'; count = 1 })
        }
        foreach ($pair in @(
            @('../../framework/winui', '../WinUI'),
            @('framework/winui', '../WinUI'),
            @('examples\loganalyzer', 'WinUILogViewer'),
            @('examples/loganalyzer', 'WinUILogViewer')
        )) {
            $old = $pair[0]
            $new = $pair[1]
            $count = ([regex]::Matches($changed, [regex]::Escape($old))).Count
            if ($count -gt 0) {
                $changed = $changed.Replace($old, $new)
                $changes.Add([ordered]@{ description = "$old -> $new"; count = $count })
            }
        }
        if ($changed -match 'examples[/\\]loganalyzer|\.\./\.\./framework/winui') {
            throw 'README.md still contains source-repository path references'
        }
        return @{ Text = $changed; Reason = 'Synchronize run instructions and sibling module paths for extracted viewer'; Changes = @($changes.ToArray()) }
    }
    $rewrites.Add($rw)

    # The extracted viewer is plain files; verify no source repository path remains in other files.
    $otherHits = @()
    foreach ($file in (Get-ChildItem -LiteralPath $viewerPath -Recurse -File)) {
        $rel = $file.FullName.Substring($viewerPath.Length + 1) -replace '\\', '/'
        if ($rel -in @('go.mod', 'p37_imports_test.go', 'README.md')) { continue }
        $content = [IO.File]::ReadAllText($file.FullName, $utf8Strict)
        if ($content.Contains('../../framework/winui') -or $content.Contains('examples/loganalyzer') -or $content.Contains('examples\loganalyzer')) {
            $otherHits += $rel
        }
    }
    if ($otherHits.Count -gt 0) { throw "unexpected source path references in extracted viewer: $($otherHits -join ', ')" }

    $sourceAfter = Get-SourceState -Repo $source
    if ($sourceAfter.Head -ne $script:SourceStateBefore.Head -or
        $sourceAfter.Ref -ne $script:SourceStateBefore.Ref -or
        $sourceAfter.StatusHash -ne $script:SourceStateBefore.StatusHash) {
        throw 'source repository state changed during export'
    }

    $mapping = [Collections.Generic.List[object]]::new()
    $phaseGroups = @{}
    foreach ($node in $keptOrder) {
        $meta = $metadataBySource[$node]
        $newHash = $newBySource[$node]
        $parentsSource = @($plan.KeptParents[$node])
        $parentsNew = @($parentsSource | ForEach-Object { $newBySource[$_] })
        $phase = $plan.KeptPhase[$node]
        $mapping.Add([ordered]@{
            source = $node
            new = $newHash
            tree = $plan.KeptTree[$node]
            path_phase = $phase
            parents_source = @($parentsSource)
            parents_new = @($parentsNew)
            subject = $meta.Subject
            author = $meta.Author
            committer = $meta.Committer
            message_sha256 = $meta.MessageSha256
        })
        if (-not $phaseGroups.ContainsKey($phase)) {
            $phaseGroups[$phase] = [ordered]@{
                path = $phase
                first_source = $node
                last_source = $node
                kept_commits = 0
            }
        }
        $phaseGroups[$phase].last_source = $node
        $phaseGroups[$phase].kept_commits++
    }
    $skippedRecords = [Collections.Generic.List[object]]::new()
    foreach ($s in $plan.Skipped) {
        $skippedRecords.Add([ordered]@{
            source = $s.source
            tree = $s.tree
            path_phase = $s.path_phase
            reason = $s.reason
            mapped_to_source = $s.mapped_to_source
            mapped_to_new = if ($s.mapped_to_source -and $newBySource.ContainsKey($s.mapped_to_source)) { $newBySource[$s.mapped_to_source] } else { $null }
            parent_count = $s.parent_count
        })
    }
    $firstKept = $keptOrder[0]
    $lastKept = $keptOrder[$keptOrder.Count - 1]
    $phaseOrder = @('internal/winui', 'framework/winui') | Where-Object { $phaseGroups.ContainsKey($_) }
    $phases = @($phaseOrder | ForEach-Object { $phaseGroups[$_] })
    $migrationSource = $null
    foreach ($node in $keptOrder) {
        if ($plan.KeptPhase[$node] -eq 'framework/winui') { $migrationSource = $node; break }
    }
    $privacyAuthors = @($mapping | ForEach-Object { "$($_.author.name) <$($_.author.email)>" } | Sort-Object -Unique)
    $skippedCountMap = @{}
    foreach ($s in $plan.Skipped) {
        if (-not $skippedCountMap.ContainsKey($s.reason)) { $skippedCountMap[$s.reason] = 0 }
        $skippedCountMap[$s.reason]++
    }
    $skippedCounts = [ordered]@{}
    foreach ($reason in ($skippedCountMap.Keys | Sort-Object)) {
        $skippedCounts[$reason] = $skippedCountMap[$reason]
    }
    $history = [ordered]@{
        schema = 'winui.history.v1'
        tool = [ordered]@{ name = 'export-winui-history.ps1'; version = '1.0.0' }
        source = [ordered]@{
            revision = $revLower
            module_path = 'framework/winui'
            module_tree = $moduleTree
            examples_path = 'examples/loganalyzer'
            examples_tree = $viewerTree
        }
        export = [ordered]@{
            repository = 'WinUI'
            viewer = 'WinUILogViewer'
            branch = 'main'
            head = $mainNew
            head_tree = $headTree
            root_commit = $newBySource[$firstKept]
            first_source_commit = $firstKept
            last_source_commit = $lastKept
            source_revision_commit = $revLower
            source_revision_maps_to = $mainNew
            kept_commit_count = $keptOrder.Count
            source_commits_with_winui_tree = $plan.TreeExistsCommits
            source_ancestors_considered = $plan.AllCommits
            source_ancestors_without_winui_tree = $plan.AllCommits - $plan.TreeExistsCommits
            skipped_commit_count = $skippedRecords.Count
            skipped_by_reason = $skippedCounts
            path_phases = $phases
            migration = [ordered]@{
                legacy_path = 'internal/winui'
                module_path = 'framework/winui'
                first_module_source_commit = $migrationSource
                first_module_new_commit = if ($migrationSource) { $newBySource[$migrationSource] } else { $null }
            }
            mapping = @($mapping.ToArray())
            skipped = @($skippedRecords.ToArray())
        }
        rules = @(
            'Read the selected WinUI subtree from the source Git object database only; framework/winui is used when present, otherwise legacy internal/winui.',
            'Chosen subtree trees are imported byte-for-byte into a new object store; commit objects are rebuilt in topological order with mapped parents.',
            'A commit whose selected tree equals its single mapped parent tree is skipped as unchanged_subtree; root-only/unrelated source commits never introduce files.',
            'Mapped parents already reachable from another mapped parent are dropped; a merge left with no independent parent and an unchanged tree is skipped as redundant_merge.',
            'Merges that combine independent preserved histories are kept, even when their tree equals one parent, so branch history stays reachable.',
            'Source author name/email/time, committer name/email/time, tree, parent order and full message are preserved; signatures and extra headers are not copied.',
            'Legacy internal/winui commits are kept as historical roots and are not claimed to be buildable standalone modules.'
        )
        reproducibility = [ordered]@{
            method = 'deterministic source trees plus preserved author/committer metadata, messages and topological mapped parents'
            same_revision_same_head_expected = $true
            verified_by = 'test-winui-history.ps1 quick repeated-export check and full validation'
        }
        privacy = [ordered]@{
            metadata_preserved = @('author name/email/date', 'committer name/email/date', 'full commit message', 'source commit IDs')
            authors_preserved = $privacyAuthors
            publication_review_required = $true
            license_status = 'undetermined'
            notes = 'Preserved author identities, timestamps, branch/merge references and commit messages may be sensitive; public release, license and remote creation require project-owner approval.'
        }
        checks = [ordered]@{
            module_matches_source_tree = $true
            working_tree_clean = $true
            fsck_full_strict = 'pass'
            branches = @($branches)
            remotes = @($remotes)
            tags = @($tags)
            external_object_store = $false
            source_repository_unchanged = $true
        }
        rewrites = @($rewrites.ToArray())
        viewer = [ordered]@{
            mode = 'plain copied files, not a Git repository'
            copied_files = $copiedViewerFiles
            source_tree = $viewerTree
            extracted_into = 'WinUILogViewer'
            module_replace = '../WinUI'
        }
        external_consumption = [ordered]@{
            status = 'pending_full_test_script'
        }
        unpublished = $true
    }
    $historyPath = Join-Path $stage 'history.json'
    Write-JsonFile -Path $historyPath -Object $history

    Remove-Item -LiteralPath $work -Recurse -Force
    Remove-Item -LiteralPath (Join-Path $stage '.p38-export-owner.json') -Force
    $entries = @(Get-ChildItem -LiteralPath $stage -Force | ForEach-Object { $_.Name } | Sort-Object)
    if (($entries -join '|') -ne 'history.json|WinUI|WinUILogViewer') {
        throw "staging root does not contain exactly WinUI, WinUILogViewer and history.json: $($entries -join ', ')"
    }

    $sourceFinal = Get-SourceState -Repo $source
    if ($sourceFinal.Head -ne $script:SourceStateBefore.Head -or
        $sourceFinal.Ref -ne $script:SourceStateBefore.Ref -or
        $sourceFinal.StatusHash -ne $script:SourceStateBefore.StatusHash) {
        throw 'source repository state changed before publication'
    }
    if (Test-PathEntryExists -Path $targetReal) {
        throw "OutDir appeared before publication: $targetReal"
    }
    $parentNow = Resolve-RealPath -Path (Split-Path -Parent $targetReal)
    if ($parentNow -ne $parentReal) { throw 'OutDir parent path changed before publication' }
    if (-not (Test-PathInsideOrEqual -Child $stage -Parent $parentReal)) { throw 'staging path escaped its parent' }
    [IO.Directory]::Move($stage, $targetReal)
    $script:StageMoved = $true
    Write-Output "P38_EXPORT_OK revision=$revLower main=$mainNew tree=$headTree commits=$($keptOrder.Count) out=$targetReal"
}

$exitCode = 0
try {
    Invoke-ExportMain
} catch {
    $message = $_.Exception.Message
    $stageCleaned = $false
    $stageRemaining = $null
    if ($script:StagePath -and -not $script:StageMoved) {
        $stageCleaned = Get-SafeStageCleanup -Stage $script:StagePath -ParentReal $script:StageParent -Token $script:StageToken
        if (-not $stageCleaned -and (Test-PathEntryExists -Path $script:StagePath)) {
            $stageRemaining = $script:StagePath
        }
    }
    $sourceChanged = $null
    if ($script:SourceRoot -and $script:SourceStateBefore) {
        try {
            $now = Get-SourceState -Repo $script:SourceRoot
            $sourceChanged = ($now.Head -ne $script:SourceStateBefore.Head) -or
                ($now.Ref -ne $script:SourceStateBefore.Ref) -or
                ($now.StatusHash -ne $script:SourceStateBefore.StatusHash)
        } catch {
            $sourceChanged = $null
        }
    }
    $failure = [ordered]@{
        status = 'failed'
        tool = 'export-winui-history.ps1'
        revision = $Revision
        requested_out = $OutDir
        error = $message
        stage_created = [bool]$script:StagePath
        stage_cleaned = $stageCleaned
        stage_remaining = $stageRemaining
        source_repository_changed = $sourceChanged
        evidence = 'failure details are emitted as this JSON record on stderr; no target directory is created or overwritten'
    }
    [Console]::Error.WriteLine((ConvertTo-Json -InputObject $failure -Depth 12))
    $exitCode = 1
} finally {
    foreach ($name in $script:EnvSaved.Keys) {
        [Environment]::SetEnvironmentVariable($name, $script:EnvSaved[$name])
    }
}
exit $exitCode
