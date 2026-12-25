# Data Corrections & Historical Quirks

Record business logic quirks that cannot be inferred from backend source code alone (e.g., legacy status codes, timezone cutovers, test accounts to exclude).

## Example
- Orders before `2025-06-01` with `channel = 'legacy_app'` should be attributed to `organic`.
