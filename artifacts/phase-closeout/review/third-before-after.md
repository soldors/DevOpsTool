# Third review before/after (f8837e5e)

Overlay: `D:/Codes/DevOpsTool/.cache/deepseek-sql-phase-closeout/review-f8837e5e/overlay.json`
Selector: `^TestPhaseThirdReview` in `./cmd/opstool`
The overlay test file was copied unchanged (SHA-256
`32262BBF2854BBDE02BCAFD01F4B12DA411D612AFED72CEAC68A04EE5F526D8D`).

## Before

TestPhaseThirdReviewConnectionChangeRequiresNewApproval:

    old approval started import against changed connection:
    host=localhost terminal="[完成] 已提交 1 行
    （读取 0 · 暂存 0 · 提交 1 · 跳过 0 · 失败 0 · 未知 0）"

The stale preview signature did not include any connection/target identity, so the
first click called `RunImport` once after the asset host changed.

TestPhaseThirdReviewCaseSensitiveColumnFallback:

    PostgreSQL search for quoted Orders navigated to different orders:
    selected="wrong-col" inspected="wrong-parent"

The loaded-node fast path compared parent/column names with `EqualFold` even for
PostgreSQL and did not require a parent OID.

## After

Both overlay tests PASS.

Target binding:
- The preview signature now includes asset ID/name, environment, driver, host,
  port, database, schema, table, credential ref, explicit `ConnectUser`, TLS mode
  and the existing source/sheet/header/mapping/mode/clear/write fields. Secret
  values are not read into the signature, logs or UI.
- `runImport` freezes one `core.Target` before starting the worker and uses it for
  secrets resolution, Preflight, Confirm, ValidateTarget/Source/Table/Confirmation
  and `RunImport`.
- On mismatch the first click refreshes preview/plan and clears `wizardConfirm`;
  it does not call `Confirm` or `RunImport`. The new target (host/port/db/schema/
  table) is shown in the step-3 target line and the “需确认” terminal text.
- RunImport call count after a host change: **0 on the stale click, 1 after the
  user approves the refreshed target**. The approved run uses the new host.
- Equivalent regressions: changed host, changed database, changed credential ref,
  clear/replace approval scoped to the same table in another schema, and a
  mid-flight target mutation that proves the run keeps the frozen snapshot.

PostgreSQL case-sensitive search:
- PostgreSQL uses exact catalog-name comparison for database, schema, parent
  object and column when OID is absent; loaded-node matching and stepwise paging
  use the same rule. With an OID, identity is required and a mismatch is not
  replaced by a same-name fallback. SQL Server keeps its existing OID and
  case-insensitive catalog behavior.
- Only `public.orders.customer` loaded, search `public."Orders".customer`: no
  wrong node selected and no wrong relation detail opened; feedback is “未找到”.
- Both `orders`/`Orders` loaded: `Orders` selects the upper-case column and opens
  the upper-case parent. Cross-schema same-name columns select by schema.
- Paged navigation reaches the target on page 2, loads its column group, selects
  the column and preserves the column selection while opening the parent detail.
- Equivalent regressions cover exact case, same-name cross schema, OID mismatch,
  view parent, and paged loading.

## Verification

- 2 new overlay tests PASS; previous 5 review tests PASS.
- `go test ./internal/...` PASS; `go vet ./...` 0.
- `go test ./...` exits 1 with the same 16 top-level `091d0c9f` baseline failures,
  no new failures.
- Isolated PostgreSQL 15 and SQL Server LocalDB wizard acceptance PASS; readbacks:
  create `2/甲,乙`; append `3/old,甲,乙`; replace `1/新`; failure keeps `1/old`.
