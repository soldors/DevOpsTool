# Followup review before/after (dd420ea9)

## Before

TestPhaseFollowupColumnHitRequiresMatchingParent:
  column hit navigated to a different table: selected="wrong-col" inspected="archived"

TestPhaseFollowupSourceChangedSinceWizardPreviewRequiresNewApproval:
  wizard started import with changed data despite no second approval:
  preview=[{SourceLine:2 Values:[1 new]}] terminal="[完成] 已提交 1 行 ..."

## After

Both overlay tests PASS.

Equivalent regressions:
- TestWizardChangedPreviewRequiresSecondApproval
- TestWizardImportSignatureCoversBindingInputs
- TestImportSnapshotKeepsConfirmedRowsWhenOriginalChanges
- TestImportSnapshotLeavesNoTempFile
- TestImportCancelMessageMatchesTransactionState
