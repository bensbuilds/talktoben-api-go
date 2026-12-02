# ADR 0007: Remove the transcribe endpoint

## Status

Accepted

## Context

[ADR 0003](0003-no-database-yet.md) listed transcribe among the API routes. The UI never called `POST /api/transcribe`, and the site has no microphone input, so the route had no caller.

The endpoint also added a multipart upload path, a 25 MiB audio limit, and a speech-to-text call in both APIs. It used `whisper-1`, which OpenAI has deprecated.

## Decision

Remove `POST /api/transcribe` from the OpenAPI contract and from the Go and Python APIs.

## Consequences

- The contract and both implementations are smaller. No multipart upload handling remains.
- Voice input would need a new ADR and a current transcription model, not `whisper-1`.
- Consequences in ADR 0003 that mention transcribe no longer apply.
