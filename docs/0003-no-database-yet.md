# ADR 0003: No database yet (content from S3 / disk)

## Status

Accepted (updated)

## Context

PostgreSQL and pgvector remain long-term options. The API serves health, profile, chat, ask-ben, and transcribe without durable conversation storage. Career notes must not live in public git.

## Decision

Load `profile.json`, `knowledge/*.md`, and `audiences/*.json` at startup from `CONTENT_S3_BUCKET` (production) or `CONTENT_DIR` (local checkout of private `talktoben-knowledge`). Do not embed content in the binary or container image. Do not store chat transcripts on the server — the browser sends history each turn.

Add PostgreSQL when a feature needs durable state. Add a vector index only after approved notes no longer fit in one prompt.

## Consequences

Content updates require a knowledge-repo merge (S3 sync) and an API process that reloads on deploy/restart. The UI can show a limited offline fallback when the API is down.
