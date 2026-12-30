param(
    [string]$GoExe = 'go',
    [switch]$Win7
)
$ErrorActionPreference = 'Stop'
$GoExe = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop).Source
$old = @{}
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    foreach ($name in 'CGO_ENABLED','GOOS','GOARCH','GOTOOLCHAIN','GOWORK') {
        $old[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    $env:GOWORK = 'off'
    if (!(Test-Path -LiteralPath 'go.mod' -PathType Leaf)) { throw 'Missing WinUI go.mod' }
    if ($Win7) {
        $root = & $GoExe env GOROOT
        if ($LASTEXITCODE -ne 0 -or !(Select-String -Quiet -LiteralPath (Join-Path $root 'src\syscall\exec_windows.go') -SimpleMatch 'isLegacyWin7ConsoleHandle')) {
            throw 'Win7 requires the XTLS/go-win7 patched SDK.'
        }
    }
    & $GoExe mod tidy -diff
    if ($LASTEXITCODE -ne 0) { throw 'WinUI module metadata is out of date.' }
    foreach ($arch in 'amd64','386') {
        $env:GOARCH = $arch
        Write-Output "WinUI $GoExe windows/$arch"
        $deps = & $GoExe list -mod=readonly -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./...
        if ($LASTEXITCODE -ne 0 -or !$deps) { throw "Cannot enumerate WinUI dependencies ($arch)" }
        $foreign = $deps | Where-Object { $_ -cnotmatch '^(github\.com/soldors/winui/|golang\.org/x/sys/windows$)' }
        if ($foreign) { throw "Unexpected WinUI dependencies ($arch) $foreign" }
        & $GoExe vet -mod=readonly ./...
        if ($LASTEXITCODE -ne 0) { throw "WinUI vet failed ($arch)" }
        & $GoExe build -mod=readonly ./...
        if ($LASTEXITCODE -ne 0) { throw "WinUI build failed ($arch)" }
        $tests = & $GoExe test -mod=readonly -v -count=1 ./...
        $status = $LASTEXITCODE
        $tests | Write-Output
        if ($status -ne 0) { throw "WinUI tests failed ($arch)" }
        $required = @('TestPrivateDesktop','TestWinUISourceGate','TestWinUIWindows','TestWinUIDualWindowRaster','TestWinUIDualWindowResources','TestWinUIExternalConsumer')
        $required += @('TestWindowLifecycle','TestOpenOwnedModalLifecycleAndFocusRestore','TestWindowScopedInput','TestWindowDualDPI','TestWindowAbortDrains',
                       'TestWindowPostedClose','TestFrameHitScope','TestCounterChanges','TestMonitorDualWindow','TestMonitorHistory','TestExternalMonitor')
        $required += @('TestChildEditClipAndDPI','TestChildEditIME','TestChildEditFirstFrame','TestOwnerDialogFocus','TestNativeChildMount',
                       'TestMonitorProcessSource','TestMonitorProcessFilter','TestMonitorProcessWindow','TestMonitorLongInterval','TestMonitorCancelSettings')
        $required += @('TestOverlayChildClip','TestOverlayAnchorIdentity','TestWidgetMenuInput','TestWidgetGeometry','TestWidgetPlotGap','TestMonitorCompactMenu')
        $required += @('TestDataViewport','TestDataPaintThemes','TestDataPaintClipping','TestDataPaintFonts','TestDataPaintRepeat',
                       'TestFormInput','TestFormRendering','TestFormSelectLabel','TestFormProgress',
                       'TestFeedbackPaintLayout','TestFeedbackPaintNarrow','TestFeedbackPaintRepeat','TestFeedbackPaintEmpty','TestFeedbackPaintFonts',
                       'TestRasterFillAlphaAndRoundedAlpha','TestWindowOpacityLifecycle','TestPanelAlphaRendering',
                       'TestFileDialogContract','TestFileDialogMultiSelect','TestFileDialogIsolation','TestFolderFallback','TestFileOwnerShutdown','TestClipboardAsync','TestClipboardRetry','TestNoticeChildAndLifetime',
                       'TestControlsDesk','TestExternalControls','TestClipboardClose')
        $required += @('TestLayoutSplit','TestPageTabLifecycle','TestBarsNavigation')
        $required += @('TestControlsNotes','TestPublicReference')
        $required += @('TestModalFrameAndBackdropTint','TestMainWindowBorderAndMaximized','TestMessageFitsAndOverflow','TestComboBoxFocusedEditToastFirstPaint','TestGalleryPaletteFormAndFeedback')
        $required += @('TestChildEditPlaceholder','TestChildEditSubmit')
        $required += @('TestActivationAndCopy','TestGallery','TestExternalGallery')
        $required += @('TestShadowFrameResults','TestLegacyAccentMaterial','TestWindowShadowTransitions','TestBackdropBlurTintAndRecovery','TestGalleryBackdropStatus')
        $required += @('TestBackdropFallbackContract','TestBackdropAlphaSurfaceAndText','TestBackdropSwitchAndThemeSyncNoLeak')
        $required += @('TestWindowKeyViewAndCloseIntercept','TestWindowCursorTopMostIconAndPlacement')
        $required += @('TestScrollViewClipAndWheelDrag','TestScrollViewClipsChildEditAndNoLeak')
        $required += @('TestImagePremulBlendAndNoLeak','TestTrayStructABIAndTruncation','TestDropViewAndShowHideLifecycle')
        $required += @('TestTrayFailuresClickAndRestore','TestFrameClipTextAndImage','TestKeyDispatchModalAndSystem')
        $required += @('TestStatusComponentsThemeAndDPI','TestPagerBoundsAndLoading','TestSliderDragAndStep')
        $required += @('TestSearchBoxDebounceAndClear','TestPathFieldLayoutAndBrowseGuard','TestMultiSelectAndTagInput','TestDateRangePresetsAndOrder','TestKeyValueEditorStableRowIDs','TestLinkAndButtonGroupRendering')
        $required += @('TestSideNavExpandCollapseAndBadge','TestDrawerBackdropClipAndNestedEdit','TestBreadcrumbOverflowMenu','TestCommandPaletteFilterNavigateAndExecute','TestStepperStatesAndCardBodyRect')
        $required += @('TestLoadingSpinnerProgressSkeletonAndButtonLoading','TestPopoverFlipPlacementAndOverlayClip','TestBarChartAndGaugeRingThemesAndDPI')
        $required += @('TestTreeTableHierarchyVirtualAndResize','TestPropertyGridGroupsSplitAndChildEdits','TestCardGridResponsiveColsAndVirtualRange')
        $required += @('TestLogViewVirtualTailHighlightAndSelection','TestComputeDiffAndDiffViewModes')
        $required += @('TestChildEditModes','TestFormValidation','TestComboBox','TestCalendarAndMessage','TestFolderContract')
        $required += @('TestTableSelectionTSV','TestTableColumns','TestTableView','TestTableVirtualCells')
        $required += @('TestNumberEdit','TestPageLoader','TestTableSparseSelectionAfterSort','TestTableModifierClicks')
        $required += @('TestEditIMECompositionLifecycle','TestEditTabOrderHiddenRemoved','TestOverlayBlocksUnderlyingAndRestoresFocus',
                       'TestFocusedEditNoticeTimeoutAndClipRestore','TestDualWindowInputIsolation30Rounds','TestEditMultilineMonoAndPlaceholder')
        $required += @('TestCellSelectionZeroValueAndDirections','TestCellSelectionShiftDragAndStaleHighlight','TestCellSelectionTSVAndCSV',
                       'TestCellSelectionSortFilterAndRevalidate','TestCellSelectionColumnsHiddenMovedAndReordered',
                       'TestTableCellWindowSelectionAndChrome','TestTableCellRowModeCompatibility','TestTableCellFrozenScrollAndLastVisible',
                       'TestTableCellMillionRowVirtualization','TestTableCellThemesDPIAndHandles','TestTableCellParentClip','TestControlsCellSelectionExample','TestControlsEditFocus')
        $required += @('TestP14IdleResizeAndMinimizedSnapshot','TestP14MaskReuseAllocations','TestP14RasterBudgetGuard','TestRasterLineMaskReuse')
        $required += @('TestP14RasterChunkFidelity','TestP14RasterMixedPatches','TestP14RasterScratchBudgetAndShrink')
        $required += @('TestP14RasterWithMaskReuseAndNesting','TestP14WindowIdleReclaimDelayed','TestP14WindowIdleReclaimThirtyCycles')
        $required += @('TestP14WindowReclaimCancelAndGuards','TestP14WindowReclaimDualWindowIsolation','TestP14WindowReclaimKeepsNativeEdit')
        $required += @('TestP15DiffViewCacheInvalidationAndLiterals','TestP15DiffViewNavigationAllocation','TestP15DiffViewReleaseOnDraw')
        $required += @('TestP15DiffViewSteadyDrawAllocations','TestP15DiffViewThemesDPIHighlight','TestP15RowSelectionSemanticsAndGradualShrink')
        $required += @('TestP15RowSelectionShrinkRetention','TestP15TableViewCapacityShrink','TestP15TableViewHysteresisAndSort')
        $required += @('TestP15TreeTableReuseAndHighWater','TestP15TreeTableSemanticsAndMultiFrame','TestP15WindowGDIHandles')
        $required += @('TestP16KeyValueEmptyAndHits','TestP16KeyValueFocusIMEAndStress','TestP16KeyValueReorderAndDrafts')
        $required += @('TestP16KeyValueRepro','TestP16KeyValueViewportBound','TestP16ParkedFocusedEdit')
        $required += @('TestP16PropertyGridScrolledContent','TestP16PropertyGridVirtualization','TestP16ScrolledContentAndImmediateFocus')
        # This one regression test itself starts an additional nested job.
        if ([Environment]::OSVersion.Version -ge [version]'6.2') { $required += 'TestCheckProcessTree' }
        foreach ($name in $required) {
            if (!($tests -match "^--- PASS: $name ")) { throw "Missing WinUI check ($arch) $name" }
        }
    }
}
finally {
    foreach ($name in $old.Keys) {
        [Environment]::SetEnvironmentVariable($name, $old[$name])
    }
    Pop-Location
}
