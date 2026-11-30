# Fourth review before/after (568c55ff)

Command:

```powershell
go test -overlay "D:/Codes/DevOpsTool/.cache/deepseek-sql-phase-closeout/review-568c55ff/overlay.json" `
  ./cmd/opstool -run '^TestPhaseFourthReview' -v -count=1 -timeout 45s
```

The overlay was used directly; the worktree test file was not modified.

## Before

TestPhaseFourthReviewTransactionChangeRequiresApproval:

    execution used previous preview's approval:
    calls=1 transaction=1
    terminal="[完成] 已提交 1 行 ..."

The append wizard switched from full transaction to per-batch commit after the
preview, but the approval signature did not include the effective transaction
mode. The first click ran once with `TransactionPerBatch`.

TestPhaseFourthReviewSchemaChangeAfterRefreshedPreviewRequiresApproval:

    execution used previous preview's approval after schema drift:
    calls=1 fingerprintChanged=true
    terminal="[完成] 已提交 1 行 ..."

After the first “需确认” refresh, the preview signature was unchanged and the
target table fingerprint was not part of the approval binding. A nullable change
produced a new plan that executed without another confirmation.

## After

Both overlay tests PASS.

Transaction mode:

- The approval signature now includes the **effective** transaction mode derived
  from mode/clear/`wizardTx`, not the raw toggle. Create/replace remain full even
  when per-batch is toggled; append switching to per-batch invalidates the preview.
- The refreshed confirmation text includes the exact semantics:
  `逐批提交（每批独立提交，取消或失败不会回滚已提交批次）`.
- Stale click: `RunImport` **0**, `Confirm` **0** (`wizardConfirm=nil`).
- Stable second approval: `RunImport` **1**, plan transaction is
  `TransactionPerBatch`.
- A plan that has not changed still runs on the first click
  (`TestRunImportUIPreflightConfirmRun`, calls=1).

Target table fingerprint:

- `wizardPreviewTableFingerprint` records the `TableFingerprint` of the plan
  shown in the “需确认” state; the 12-character fingerprint is shown in the
  step-3 target line and the refresh terminal text.
- Every subsequent Preflight compares the new plan fingerprint with the confirmed
  one. A mismatch returns to “需确认”, clears `wizardConfirm`, refreshes plan and
  fingerprint; that click performs `Confirm` **0** and `RunImport` **0**.
- Stable third click: `RunImport` **1** with the refreshed fingerprint.
- `ExecuteImport` still calls `ValidateTable` after opening the import session,
  preserving protection against drift after confirmation.

Equivalent regressions:

- `TestWizardTransactionChangeRequiresSecondApproval`
- `TestWizardTableFingerprintChangeAfterPromptRequiresAnotherApproval`
- `TestRunImportUIPreflightConfirmRun` (one-click unchanged plan)
- Existing target freeze, source freeze, column navigation, and cancel terminal
  tests continue to pass.

## Verification

- 2 new overlay tests PASS.
- Previous 7 review tests PASS.
- Import/wizard targeted tests PASS.
- `go test ./internal/...` PASS; `go vet ./...` 0.
- `go test ./...` exits 1 with the same 16 `091d0c9f` baseline failures, no new.
- PostgreSQL 15 and SQL Server LocalDB real wizard acceptance PASS; readbacks:
  create `2/甲,乙`; append `3/old,甲,乙`; replace `1/新`; failure keeps `1/old`.
- Rebuilt amd64/386; both `-smoke -render gdi` exit 0. SHA256:
  x64 `F44F640713BB3B5F63309512E7C7567FE0D348ED400CF50CCE88AE837E5D2405`,
  x86 `CFEC4A3FD7BB85BBF75340D3759144912496770DF87FA5B4F3D1D5D557CB5E28`.
