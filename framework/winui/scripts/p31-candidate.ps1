# P31 local release-candidate drill for the standalone WinUI module.
# Never tags, pushes, signs, uploads or publishes. Artifacts stay outside Git.
[CmdletBinding()]
param(
    [ValidateSet('Full','Validate')][string]$Mode = 'Full',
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

$script:Module = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).Path.TrimEnd('\')
$script:Repo = $null
$script:Rev = $null
$script:Tree = $null
$script:Checks = [System.Collections.Generic.List[object]]::new()
$script:Steps = [System.Collections.Generic.List[object]]::new()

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
    $script:Steps.Add([ordered]@{ name = $Name; ok = $Ok; exit_code = $Exit; elapsed_ms = $Ms; detail = $Detail })
    if (!$Ok) { throw "P31 step '$Name' failed (exit $Exit): $($Detail.Substring([Math]::Max(0, $Detail.Length - 800)))" }
}
function Resolve-P31Go([string]$Name) {
    $found = @(Get-Command -Name $Name -CommandType Application -ErrorAction Stop)
    # Both the modern SDK and the Win7 patched SDK can be on PATH at once.
    $modern = $found | Where-Object { $_.Source -notmatch '(?i)go-win7|xtls' } | Select-Object -First 1
    if ($modern) { return $modern.Source }
    return $found[0].Source
}
function Invoke-P31Step([string]$Name, [scriptblock]$Body) {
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
function Test-P31Archive([string]$Zip, [string]$Expected, [string]$WorkDir) {
    if ([string]::IsNullOrWhiteSpace($Zip) -or !(Test-Path -LiteralPath $Zip -PathType Leaf)) { throw 'Missing archive.' }
    # Verify the digest before any extraction: only trusted candidates are unpacked.
    $actual = Get-P31SHA256 $Zip
    if ($Expected -notmatch '^[0-9a-fA-F]{64}$') { throw 'ExpectedSHA256 is required to validate an archive.' }
    if ($actual -ne $Expected.ToUpperInvariant()) { throw "SHA256 mismatch: got $actual want $Expected" }
    $base = if ($WorkDir) { Resolve-P31Path $WorkDir } else { Split-Path -Parent (Resolve-P31Path $Zip) }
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
                if ([IO.File]::ReadAllText($item.FullName) -match $script:AbsoluteDevPath) {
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
$report = [ordered]@{
    task = 'P31'
    kind = 'local-release-candidate-drill'
    formal_release = $false
    version = $Version
    mode = $Mode
    generated_at_utc = [DateTime]::UtcNow.ToString('o')
    status = 'running'
    baseline_sha256_expected = $BaselineSHA256
}

try {
    # Version format is strict: only explicit release-candidate identifiers.
    # Custom digests are only for negative fixtures in Validate mode.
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
        $scanBase = if ($ReportPath) { Split-Path -Parent (Resolve-P31Path $ReportPath) } else { [IO.Path]::GetTempPath() }
        if (Test-P31Inside $scanBase $mod) { $scanBase = [IO.Path]::GetTempPath() }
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
        $report | ConvertTo-Json -Depth 6
        return
    }

    # Full local candidate drill requires explicit baseline, out dir and Win7 SDK.
    if (!$Baseline -or !$OutDir -or !$Win7GoExe) { throw 'Full mode requires -Baseline, -OutDir and -Win7GoExe.' }
    $dest = Resolve-P31Path $OutDir
    $win7 = Resolve-P31Go $Win7GoExe
    $go = Resolve-P31Go $GoExe
    $report.go_version = (& $go version | Out-String).Trim()
    $report.win7_go_version = (& $win7 version | Out-String).Trim()
    $report.win7_goroot = (& $win7 env GOROOT | Out-String).Trim()
    $report.architectures = @('amd64','386')
    $report.api_baseline_sha256 = Get-P31SHA256 (Resolve-P31Path $Baseline)
    $report.source_module = 'github.com/soldors/winui'

    Push-Location -LiteralPath $mod
    try {
        $dirty = git status --porcelain -- .
        if ($LASTEXITCODE -or $dirty) { throw 'WinUI module is dirty; a clean committed checkout is required.' }
        $script:Rev = git rev-parse --verify HEAD
        if ($LASTEXITCODE -or !$script:Rev) { throw 'No committed source.' }
        $script:Tree = git rev-parse --verify "$($script:Rev):./"
        if ($LASTEXITCODE -or !$script:Tree) { throw 'Cannot resolve module tree.' }
        $script:Repo = git rev-parse --show-toplevel
        if ($LASTEXITCODE -or !$script:Repo) { throw 'Cannot resolve Git root.' }
    } finally { Pop-Location }
    $report.source_commit = $script:Rev
    $report.module_tree = $script:Tree
    Add-P31Check 'module_clean' $true "rev=$($script:Rev.Substring(0,12)) tree=$($script:Tree.Substring(0,12))"

    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $scratch = Join-Path (Split-Path -Parent $dest) ('.p31-check-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $scratch | Out-Null
    $report.scratch_dir = $scratch
    $logPath = Join-Path $dest 'p31-steps.log'
    $oldToolchain = $env:GOTOOLCHAIN
    $oldProxy = $env:GOPROXY
    $oldWork = $env:GOWORK
    $oldCgo = $env:CGO_ENABLED
    $oldArch = $env:GOARCH
    try {
        $env:GOWORK = 'off'
        $env:GOPROXY = 'off'
        $env:CGO_ENABLED = '0'
        $env:GOARCH = 'amd64'
        $env:GOTOOLCHAIN = 'local'

        $apiText = Invoke-P31Step 'api_baseline' { & (Join-Path $mod 'scripts\check-winui-api.ps1') -Baseline (Resolve-P31Path $Baseline) -GoExe $go }
        $report.api_summary = ($apiText -split "`n" | Where-Object { $_ -match 'declarations,|ADDED|REMOVED|CHANGED|STRUCT' }) -join ' | '

        $zipName = "winui-source-$($script:Rev.Substring(0,12)).zip"
        $zip = Join-Path $scratch $zipName
        Invoke-P31Step 'archive_source' {
            git -C $script:Repo archive --format=zip --prefix=winui/ "--output=$zip" $script:Tree
            if ($LASTEXITCODE) { throw 'git archive failed.' }
        }
        $sha = Get-P31SHA256 $zip
        Invoke-P31Step 'verify_digest' {
            & (Join-Path $mod 'scripts\package-winui.ps1') -Archive $zip -ExpectedSHA256 $sha
            if ($LASTEXITCODE) { throw 'P24 verify failed.' }
        }
        $info = Test-P31Archive $zip $sha $scratch
        Add-P31Check 'archive_safety' $true "entries=$($info.entries) digest=$sha"

        $trusted = Join-Path $scratch 'trusted'
        Invoke-P31Step 'trusted_unpack' {
            Expand-Archive -LiteralPath $zip -DestinationPath $trusted | Out-Null
            if (!(Select-String -Quiet -LiteralPath (Join-Path $trusted 'winui\go.mod') -Pattern '^module github\.com/soldors/winui$')) {
                throw 'Unexpected unpacked module.'
            }
        }
        $trustedMod = Join-Path $trusted 'winui'
        $report.source_zip = Join-Path $dest $zipName
        $report.source_sha256 = $sha
        $report.trusted_unpack = $trustedMod

        Invoke-P31Step 'toolchain_modern' { & (Join-Path $trustedMod 'scripts\test-winui.ps1') -GoExe $go }
        Invoke-P31Step 'toolchain_win7' { & (Join-Path $trustedMod 'scripts\test-winui.ps1') -Win7 -GoExe $win7 }

        $templateParent = Join-Path $scratch '独立 外部 消费'
        $templateDir = Join-Path $templateParent '我的 模板 应用'
        Invoke-P31Step 'template_generate' {
            # Run the P24 generator in its own PowerShell process so its strict
            # error preference cannot turn go mod init informational stderr
            # into a terminating error inside the drill.
            & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass `
                -File (Join-Path $trustedMod 'scripts\new-winui-project.ps1') `
                -ProjectDir $templateDir -Module 'example.org/p31/template-consumer' `
                -WinUI $trustedMod -GoExe $go
            if ($LASTEXITCODE) { throw 'template generation failed.' }
        }
        # Verify the effective module, including paths quoted by go mod edit.
        Push-Location -LiteralPath $templateDir
        try {
            $resolved = & $go list -mod=readonly -m -f '{{with .Replace}}{{.Dir}}{{end}}' github.com/soldors/winui
            if ($LASTEXITCODE -or !$resolved -or ![IO.Path]::GetFullPath($resolved).Equals(
                [IO.Path]::GetFullPath($trustedMod), [StringComparison]::OrdinalIgnoreCase)) {
                throw "Template did not resolve the unpacked candidate: $resolved"
            }
            $wantReplace = $resolved
        } finally { Pop-Location }
        $templateMatrix = [ordered]@{}
        foreach ($arch in 'amd64','386') {
            $env:GOARCH = $arch
            $exe = Join-Path $templateDir "p31-template-$arch.exe"
            Invoke-P31Step "template_$arch" {
                Push-Location -LiteralPath $templateDir
                try {
                    & $go build -mod=readonly -o $exe .
                    if ($LASTEXITCODE) { throw 'template build failed.' }
                    & $exe -smoke
                    if ($LASTEXITCODE) { throw 'template smoke failed.' }
                    $deps = & $go list -mod=readonly -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' .
                    if ($LASTEXITCODE) { throw 'template deps failed.' }
                    $foreign = @($deps | Where-Object { $_ -and $_ -cnotmatch '^(example\.org/p31/template-consumer|github\.com/soldors/winui/|golang\.org/x/sys/windows$)' })
                    if ($foreign) { throw "unexpected dependencies: $foreign" }
                    "template $arch deps=$($deps.Count)"
                } finally { Pop-Location }
            }
            $templateMatrix[$arch] = 'PASS'
        }
        $report.template = [ordered]@{ project = $templateDir; replace = $wantReplace; matrix = $templateMatrix }

        $examples = [ordered]@{
            hello         = @('-dark')
            monitor       = @('-smoke')
            controls      = @('-smoke')
            gallery       = @('-smoke')
            accessibility = @('-smoke')
            textviewer    = @('-smoke')
            workspace     = @('-smoke')
        }
        $exampleMatrix = [ordered]@{}
        foreach ($arch in 'amd64','386') {
            $env:GOARCH = $arch
            $exampleMatrix[$arch] = [ordered]@{}
            foreach ($name in $examples.Keys) {
                $runArgs = @('run','-mod=readonly',"./examples/$name") + $examples[$name]
                if ($name -eq 'hello') {
                    $png = Join-Path $scratch "hello-$arch.png"
                    $runArgs += @('-out', $png)
                }
                Invoke-P31Step "example_${name}_${arch}" {
                    Push-Location -LiteralPath $trustedMod
                    try {
                        & $go @runArgs | Out-Null
                        if ($LASTEXITCODE) { throw "example $name failed." }
                        if ($name -eq 'hello' -and !(Test-Path -LiteralPath $png -PathType Leaf)) { throw 'hello PNG missing.' }
                        "example $name $arch PASS"
                    } finally { Pop-Location }
                }
                $exampleMatrix[$arch][$name] = 'PASS'
            }
        }
        $report.example_matrix = $exampleMatrix

        $shaPath = "$zip.sha256"
        [IO.File]::Copy($zip, (Join-Path $dest $zipName), $false)
        $actualFinal = Get-P31SHA256 (Join-Path $dest $zipName)
        if ($actualFinal -ne $sha) { throw 'Final archive copy digest mismatch.' }
        [IO.File]::WriteAllText($shaPath, "$sha  $zipName" + [Environment]::NewLine, [Text.Encoding]::ASCII)
        [IO.File]::Copy($shaPath, (Join-Path $dest "$zipName.sha256"), $false)

        $report.status = 'pass'
        $report.steps = $script:Steps.ToArray()
        $report.checks = $script:Checks.ToArray()
        [IO.File]::WriteAllLines($logPath, ($script:Steps | ForEach-Object { "{0}`t{1}`texit={2}`tms={3}`t{4}" -f $_.name, $_.ok, $_.exit_code, $_.elapsed_ms, ($_.detail -replace '\s+',' ') }))
        Write-P31Report (Join-Path $dest 'p31-candidate.json') $report
        Write-P31Report $ReportPath $report
        $lines = @(
            "P31 $Version LOCAL CANDIDATE DRILL (NOT RELEASED)",
            "SOURCE_COMMIT=$($script:Rev)",
            "MODULE_TREE=$($script:Tree)",
            "GO_MODERN=$($report.go_version)",
            "GO_WIN7=$($report.win7_go_version)",
            "ARCHITECTURES=amd64,386",
            "API_BASELINE=$($report.api_baseline) SHA256=$($report.api_baseline_sha256)",
            "ARCHIVE=$zipName",
            "SHA256=$sha",
            "STEPS=$($script:Steps.Count) PASS=$((@($script:Steps | Where-Object ok)).Count)",
            "TEMPLATE=PASS (amd64,386)",
            "EXAMPLES=PASS (hello,monitor,controls,gallery,accessibility,textviewer,workspace x amd64,386)",
            "NOTE=Local source candidate for the recorded module tree only. No tag or upload."
        )
        [IO.File]::WriteAllLines((Join-Path $dest 'p31-manifest.txt'), $lines)
        $report | ConvertTo-Json -Depth 6
    } catch {
        $report.status = 'failed'
        $report.failure = $_.Exception.Message
        $report.steps = $script:Steps.ToArray()
        $report.checks = $script:Checks.ToArray()
        # Preserve diagnostics; never overwrite an existing candidate archive.
        if (Test-Path -LiteralPath $dest -PathType Container) {
            [IO.File]::WriteAllLines($logPath, (@("FAILED: $($_.Exception.Message)") + ($script:Steps | ForEach-Object { "{0}`t{1}`texit={2}`tms={3}" -f $_.name, $_.ok, $_.exit_code, $_.elapsed_ms })))
            Write-P31Report (Join-Path $dest 'p31-failure.json') $report
        }
        Write-P31Report $ReportPath $report
        $report | ConvertTo-Json -Depth 6
        throw
    } finally {
        $env:GOTOOLCHAIN = $oldToolchain
        $env:GOPROXY = $oldProxy
        $env:GOWORK = $oldWork
        $env:CGO_ENABLED = $oldCgo
        $env:GOARCH = $oldArch
        # Scratch trees are kept outside the candidate directory for diagnosis;
        # bulk recursive deletion is intentionally avoided.
        $report.scratch_dir = $scratch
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
