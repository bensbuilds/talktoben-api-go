---
name: talktoben-api-go
description: Standards and workflows for the TalkToBen Go API reference implementation. Use when changing handlers, content loading, OpenAPI, chat/SSE, deploy, or CI for talktoben-api-go.
---

# TalkToBen Go API skill

## Hard rules

1. **Contract lives in `talktoben-openapi`** — vendor `openapi.yaml` here; CI drift-checks against that repo. Python must match.
2. **Content is external** — `CONTENT_S3_BUCKET` or `CONTENT_DIR` only. Never commit `profile.json` / `knowledge/` / `audiences/`.
3. **CORS is one origin** — reject `*`.
4. **No transcript storage** — browser sends history each turn; SSE `token` / `done` / `error`.

## Local checks

```powershell
gofmt -l .
go vet ./...
# optional: make lint
$env:CONTENT_DIR = "C:\Repos\talktoben-knowledge"
go test ./...
```

## S3 layout (shared)

```
profile.json
knowledge/*.md   # fixed ordered set
audiences/<id>.json
```

## Related

- UI: `talktoben.ai`
- Twin: `talktoben-api-python`
- Content: `talktoben-knowledge`
