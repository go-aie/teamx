## Member configuration recovery

Check the exact member/account, `status=completed` and `result.status=applied|preserved`
before reporting saved settings. A completed save needs no acknowledge or extra get;
member receipts have no connection/selection result-version acknowledgment. A saved
configuration proves neither current capability, event reception nor business completion.

For timeout, interruption, unknown or partial application, inspect the original
receipt, then current settings only when needed:

```sh
teamx platforms member status --source-seq ORIGINAL_SEQ
teamx platforms member get --platform-id ORIGINAL_ID
```

Use `--operation-id ORIGINAL_OPERATION_ID` for status when already known. Status
never reapplies work; receipts are historical, so explicit current-state queries
use get. Preserve the original source/ID and input; never retry unknown work under a new source or ID.
A failed, partial or missing lookup after timeout does not prove non-application.
On conflict inspect and reconcile without silently replacing observed versions.
Pending/error notification application uses settings retry-apply recovery, not
resubmission of the old intent. Apply newer human restrictions before continuation.
