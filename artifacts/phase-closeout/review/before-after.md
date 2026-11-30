# Review overlay before/after

## Before (HEAD 76b7c769)

TestPhaseCloseoutReviewUnconfirmedBytesNeverCommit:
  unconfirmed source rows executed: state=failed tx=partial-committed committed=1 args=[[1 new]]
  err=datatransfer.import.source: state: 导入期间源文件发生变化，请重新预检

TestPhaseCloseoutReviewColumnSearchKeepsColumnSelected:
  column hit selected "table" rather than "col"

TestPhaseCloseoutReviewCancelBeforeTransactionDoesNotClaimRollback:
  UI claimed rollback when no transaction was opened:
  "[已取消] 事务已回滚"

## After

Three overlay tests PASS. Equivalent regressions:
- TestImportSnapshotKeepsConfirmedRowsWhenOriginalChanges
- TestImportSnapshotLeavesNoTempFile
- TestImportCancelMessageMatchesTransactionState
