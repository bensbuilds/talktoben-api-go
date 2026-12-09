---
name: talktoben-api-go
description: Standards and workflows for the TalkToBen Go API reference implementation. Use when changing handlers, content loading, OpenAPI, chat/SSE, deploy, or CI for talktoben-api-go.
---

# TalkToBen Go API skill

## Hard rules

1. **Contract lives in `talktoben-openapi`** — vendor `openapi.yaml` here; CI drift-checks against that repo. Python must match.
2. **Content is external** — `CONTENT_S3_BUCKET` or `CONTENT_DIR` only. Never commit `profile.json` / `knowledge/` / `audiences/`.
3. **CORS is an allowlist of exact origins** — comma-separated, reject `*`.
4. **Transcripts stay in the browser** — each turn resends history; SSE `token` / `done` / `error`. The API may append the latest question (`CHAT_QUESTION_LOG_PATH`) and an Ask Ben question plus reply (`ASK_BEN_LOG_PATH`). It does not store the full transcript.

## Quality bar

1. **100% statement coverage** of `./internal/...` — use fixtures/mocks (no real knowledge in git). Exclude `cmd/*/main.go` entrypoints only; document that exclusion. Gate CI with `go test ./internal/... -coverprofile=...` and fail under 100% once the suite reaches it (until then keep raising coverage; do not regress).
2. **100% godoc** on exported identifiers in `internal/` and any public packages. One-line package comments on every package. CI runs `go run ./scripts/checkgodoc`.
3. **No smells** — `gofmt`, `go vet`, prefer `make lint` / golangci-lint clean. No unused code, silent swallowed errors, or duplicated OpenAPI behavior vs Python.

## Local checks

```powershell
gofmt -l .
go vet ./...
go run ./scripts/checkgodoc
# optional: make lint
$env:CONTENT_DIR = "C:\Repos\talktoben-knowledge"
$env:CHAT_PROVIDER = "stub"
go test ./internal/... -coverprofile=coverage.out
go tool cover -func=coverage.out
```

## S3 layout (shared)

```
profile.json
knowledge/*.md   # fixed ordered set
audiences/<id>.json
```

## Docs

Update `README.md` in the same change when config, routes, CI, or deploy facts change. The config table includes `ASK_BEN_LOG_PATH`, `ASK_BEN_WEBHOOK_URL`, and `CHAT_QUESTION_LOG_PATH`. The CI blurb includes the Schemathesis contract job, and calls it report-only when that job sets `continue-on-error`. If visitor-facing storage or routes change, also update `talktoben.ai` `components/under-the-hood.tsx` and `talktoben-knowledge` `knowledge/site.md`. Follow `portfolio-docs` for the full map.

## Related

- UI: `talktoben.ai`
- Twin: `talktoben-api-python`
- Content: `talktoben-knowledge`
