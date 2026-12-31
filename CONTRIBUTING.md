# Contributing to Chartrun

Thank you for your interest in contributing to Chartrun!

## Development Prerequisites

- Go 1.25+ (with CGO enabled for embedded DuckDB)
- Node.js 22+ and npm

## Local Setup & Workflow

```bash
# 1. Build the embedded React console
make web

# 2. Build the unified binary
make build

# 3. Run full backend & frontend checks before opening a PR
make check
```

## Running Tests

- Backend unit & E2E tests:
  ```bash
  go test -race -cover ./...
  ```
- Frontend unit & component tests (Vitest):
  ```bash
  cd web && npm run test
  ```
- Frontend browser E2E smoke tests (Playwright, against a running server):
  ```bash
  cd web && npx playwright install chromium
  CHARTRUN_E2E_PASSWORD=<password> npm run test:e2e
  ```

## Pull Request Guidelines

- Keep PRs focused and include regression tests for bug fixes or new features.
- Run `gofmt -w cmd ee internal`, `go vet ./...`, and `make check` before submitting.
- Respect the Open-Core boundary: Community packages live under `cmd/` and `internal/`; commercial Pro extensions live under `ee/`.
- Never commit secrets, local SQLite databases, or `.chartrun-license.env`.
