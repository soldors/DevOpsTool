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
        # Real UIA clients in host and uitest share Windows session resources.
        # Serialize test binaries while keeping their timeouts and checks intact.
        $tests = & $GoExe test -p 1 -mod=readonly -v -count=1 ./...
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
        $required += @('TestP17IdleReclaimDeadlineAndRestore','TestP17ResourceStress','TestP18CellDragAutoScrollAndStop')
        $required += @('TestP18CellDragAutoScrollHorizontalFrozen','TestP18CellDragAutoScrollStopsOnExternalPageAndFocusLoss','TestP18CellEditDoubleClickF2EnterEscTabAndValidation')
        $required += @('TestP18CellEditRechecksPermission','TestP18CellEditRevalidateAndStaleTarget','TestP18CellEditThemesDPIAndHandles')
        $required += @('TestP18CellExportBackgroundAtomicSuccess','TestP18CellExportCancelPreservesTarget','TestP18CellExportCompletedGenerationsReleaseWindowWatchers')
        $required += @('TestP18CellExportRenameFailureAndSupersede','TestP18CellExportSyncProgressCancelAndWriterErrors','TestP18CellExportWindowCloseCleansTempWithoutSuccess')
        $required += @('TestP18CellExportWriterOptionAndNoSelection','TestP18ControlsCopyLimitAndStreamingExport','TestP18ControlsHostToCellEditEndToEnd')
        $required += @('TestP18DoubleClickReleaseActivatesOnce','TestP18EditExplicitTabRouting','TestP18HorizontalNavigationRevealAndFrozen')
        $required += @('TestP18KeyboardNavigationAndSelectAll','TestP18LastCellCancellation','TestP18LegacyDragViewStillReceivesDrag')
        $required += @('TestP18PressInfoModifiersAndDragOwnerCaptureLoss','TestP20AccessibilityDefaultOffAndZeroFrameAlloc','TestP20CandidateUsesFocusedCaret')
        $required += @('TestP20CloseDiscardsComposition','TestP20DualWindowIMEAndCrossRouting','TestP20ExampleFocusSwitchAndClose')
        $required += @('TestP20ExampleSystemUIAClientReadsRootName','TestP20IMECandidateDPIAndScrollDelta','TestP20IMECandidatePureGeometryBoundary')
        $required += @('TestP20ProviderCrossThreadCloseRaceAndReentry','TestP20ScrollParkReturnAndWindowReopen','TestP20SemanticsFocusGeometryDedupAndNoSecretLeak')
        $required += @('TestP20SemanticsGeometryDPIMoveOverlayModalAndHide','TestP20TabShiftTabButtonAndOverlayRouting','TestP20ThirtyOpenCloseFocusCyclesGDIUSERAndProviderBaselines')
        $required += @('TestP20TwoWindowCandidateIsolation','TestP20WMGetObjectRoutingCapabilityAndIllegalRequests','TestP20Win32SimpleProviderABI')
        $required += @('TestP20Win32SimpleProviderConcurrentReadersAndMissingSystemAPI','TestP20Win32SimpleProviderExternalRefAfterWindowGone','TestP20Win32UiaReturnProviderFailurePreservesRefs')
        $required += @('TestP21BoundedSourceCRLFChunkSplitsAndUTF8','TestP21BoundedSourceDualCapsTruncationAndMonotonicIDs','TestP21BoundedWorkerIncrementalAndEvictionRebase')
        $required += @('TestP21DenseIncrementalContinuation','TestP21DenseNavigationInBothDirections','TestP21ExampleContinuousAppendPauseFollowAndEviction')
        $required += @('TestP21ExampleSearchNavEvictionAndSelectionIO','TestP21ExternalSourceUIBatchesAndExactMatches','TestP21ExternalTailEditIncrementalAndSelectionIO')
        $required += @('TestP21LiteralSearchCaseFoldOriginalByteOffsets','TestP21MixedBudgetAndPrefix','TestP21NextPrevBeyondRetainedCacheAndCaseOption')
        $required += @('TestP21SparseNavigationBatchBudgetAndWrap','TestP21PendingNavigationIsolation','TestP21SparseWorkerAndQueuePressure')
        $required += @('TestP21QueueBackpressureAndReplacement','TestP21RealWindowKeyboardScrollbarsSelectionAndDPIThemes','TestP21SearchStaleResultGuardsCancelResetAndWindowClose')
        $required += @('TestP21SelectionSourceIsolation','TestP21SelectionWriteShortWritesErrorsAndCancel','TestP21SliceLogSource')
        $required += @('TestP21SourceAtCallsProportionalToVisibleNotTotal','TestP21TextViewEvictionFollowSelectionAndLongLineWindow','TestP21ThirtyRoundsSwitchSearchCancelGDIUSERAndTasksExit')
        $required += @('TestP22DisplayChangeRechecksOnceWithoutActivation','TestP22PureDPICrossMatrixAnd100RepeatNoDrift','TestP22PureInt32ExtremesAndOverflowSafety')
        $required += @('TestP22PurePlacementProbeRectOverflow','TestP22PureRecheckWindowPlacementMatrix','TestP22PureResolveWindowStatePlacementMatrix')
        $required += @('TestP22PureWorkspaceAndScreenRectConversion','TestP22RealRecheckPlacementGuardsFocusZOrderAndStates','TestP22RealThirtyRoundLightDarkAndSyntheticDPI')
        $required += @('TestP22RealTwoWindowLayoutRoundtripAndStateStates','TestP22RecheckCloseButtonReachable','TestP22ReproClampInt32Overflow')
        $required += @('TestP22ReproWindowPlacementRestoreState','TestP22Win32MonitorCollectionAndPlacementPrimitives','TestP22WorkspaceExampleTwoWindowSaveExitRestoreRecheck')
        $required += @('TestP22WorkspaceJSONPersistenceFallbackAndRoundtrip','TestP22WorkspaceWriteFailurePreservesOldAndCleansTemp')
        $required += 'TestP20ReentrantRootQuery'
        $required += @('TestExternalAccessibility','TestExternalTextViewer','TestExternalWorkspace')
        $required += @('TestP24CompareAPI','TestP24DeclarationChanges','TestP24NewProject')
        $required += @(
            'TestP26ChildFocusUIAAndNestedClipSurvivePartial',
            'TestP26ConservativePathsAudit',
            'TestP26DamageMergeFullDominanceAndEmpty',
            'TestP26DualWindowIsolation',
            'TestP26HiddenMinimizedAndThirtyRestores',
            'TestP26HoverDamageMatrixDPIThemeBackdrop',
            'TestP26HoverDamagePartialFrameAndPixelEquivalence',
            'TestP26MonitorHoverRealPath',
            'TestP26TextMeasureCacheCapacityIsolationAndCleanup',
            'TestP26TextMeasureKeysLayoutAndFallback',
            'TestP26TextMeasureRepeatedShortStrings',
            'TestP27CharacterPointerDragWrapGutterAndTabs',
            'TestP27CharacterSelectionRangesCopyAndEviction',
            'TestP27ChunkBoundaryCrossMatchesNonOverlapAndCaseFold',
            'TestP27ChunkedLineFixtures',
            'TestP27ExampleOpenFileButtonOnDemand',
            'TestP27FileLimitsAndQueue',
            'TestP27FileOwnerClose',
            'TestP27FilePageUTF8Boundary',
            'TestP27FileSourceEmptyInvalidBinaryAndLongLine',
            'TestP27FileThirtyRoundCloseCancelAndReopen',
            'TestP27FixedViewportAllocationsNotProportionalToTotal',
            'TestP27LongLineWorkerYieldsAndCancels',
            'TestP27SearchBatchHardBoundary',
            'TestP27SearchBudgetLongLineEmptyLinesCapsAndNavigation',
            'TestP27SearchRevealsLongMatch',
            'TestP27WrapLazyLayoutLogicalAnchorSearchAndJump',
            'TestP27WrappedScrollingAfterHistoryAndEnd',
            'TestP27WrappedViewportStorage',
            'TestP28VisualControlledEvidenceSamples',
            'TestP28VisualFailureArtifactsUniqueAndWriteErrors',
            'TestP28VisualFontPixelsTextCheckboxesAndRegions',
            'TestP28VisualLayoutPositiveAndControlledBadCases',
            'TestP28VisualThirtyRoundHandleStability'
        )
        $required += @(
            'TestP29BatchPasteFillUndoRedoAndSelection',
            'TestP29BatchRejectsMiddleCellZeroWritesBoundsLimitsAndUnsupported',
            'TestP29BatchSourceIdentityGuards',
            'TestP29BatchStaleRequestsAfterViewSourceSelectionAndPermissions',
            'TestP29ColumnFiltersMultiColumnCaseEmptyAndClear',
            'TestP29ControlsExportMatchesFilteredSelection',
            'TestP29ControlsFiltersLayoutPasteHistoryAndStaleRequests',
            'TestP29ControlsStalePasteAfterWindowCloseIsIgnored',
            'TestP29FilteredViewCtrlShiftDragTabAndSameKeySourceSwap',
            'TestP29FilteredViewStableSortPaginationAndKeep',
            'TestP29HistoryConflictsBoundsCloneAndRelease',
            'TestP29LayoutRestoreAtomicRejectsAndRevalidates',
            'TestP29MillionRowFilteredViewportAndCellTextCalls',
            'TestP29OverBudgetHistoryDoesNotClonePayload',
            'TestP29ParseTSVQuotesNewlinesCRLFTrailingBlankEmptyAndLimits',
            'TestP29ThemesDPIFilterInputHitAndThirtyRoundHandles',
            'TestP29ThirtyRoundOpenCloseInputAndHandles',
            'TestP29VersionedLayoutRoundTripAndSerialization',
            'TestP31CandidateAPISignatureDiff',
            'TestP31CandidateArchiveSafety',
            'TestP31CandidateBaselineMismatch',
            'TestP31CandidateCorruptArchive',
            'TestP31CandidateDigestMismatch',
            'TestP31CandidateDirtyModuleRejected',
            'TestP31CandidateFailurePreservesOldCandidate',
            'TestP31CandidateOutDirConflict',
            'TestP31CandidateReportAndDigestGuards',
            'TestP31CandidateValidatePass',
            'TestP31CandidateVersionInvalid',
            'TestP34MillionTableViewportAndBatchGuard',
            'TestP34ReclaimGDIAndRestoreSerial',
            'TestP34TextViewStaleCallbackAndCancelIsolation',
            'TestP34MixedResources',
            'TestP34ReportValidationGo',
            'TestP34ReportValidation',
            'TestP34ScriptLiveGuards',
            'TestP35LayoutRules','TestP35GridStack','TestP35SplitPane','TestP35LayoutDPIAndHandles',
            'TestP35LayoutReuse','TestP35ExternalLayout','TestP35IndependentLayersAndWideSpans',
            'TestP36ProviderABI','TestP36ClientTree','TestP36VirtualTable','TestP36FocusAndConflicts',
            'TestP36HighContrast','TestP36IMESessionRecovery','TestP36ProviderRelease',
            'TestP36VirtualKeyIdentity','TestP36TableFocusIdentity','TestUiaFragmentUnitProviderAndPatterns',
            'TestP36ClientInitFailureClosesWorker',
            'TestP39Documentation','TestP39TemplateDefault','TestP39TemplateWorkbench',
            'TestP39TemplateSafety','TestP39TemplateOffline','TestP40CandidateMatrix',
            'TestP40CandidateProvenance','TestP40CandidateFailures','TestP40Readiness','TestP40StandaloneRoot'
        )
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
