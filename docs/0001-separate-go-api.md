# ADR 0001: Separate API process (multi-repo)

## Status

Accepted (updated after public split)

## Context

TalkToBen started as a monorepo (`apps/web` + `services/api`). The public portfolio now splits UI and language-specific APIs so each can stand alone, while career content stays private.

## Decision

- **UI:** public [`talktoben.ai`](https://github.com/bensbuilds/talktoben.ai) (Next.js)
- **APIs:** public [`talktoben-api-go`](https://github.com/bensbuilds/talktoben-api-go) (reference) and [`talktoben-api-python`](https://github.com/bensbuilds/talktoben-api-python)
- **Contract:** [`talktoben-openapi`](https://github.com/bensbuilds/talktoben-openapi)
- **Content:** private `talktoben-knowledge` → S3 / `CONTENT_DIR`

The browser and Next.js server call the HTTP API. The API does not import Next.js. OpenAI keys stay on the API side.

## Consequences

Multiple local processes and deployments. The website can be replaced without rewriting APIs. Implementations must stay on the shared OpenAPI + knowledge layout.
