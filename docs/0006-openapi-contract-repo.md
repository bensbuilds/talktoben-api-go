# ADR 0006: Shared OpenAPI contract repo

## Status

Accepted

## Context

Go and Python both need the same HTTP contract. Copy-paste YAML drifts.

## Decision

Own `openapi.yaml` in [`talktoben-openapi`](https://github.com/bensbuilds/talktoben-openapi). This repo vendors a copy; CI runs `scripts/check-openapi-drift.sh` against that repo’s `main`.

## Consequences

Contract PRs are separate and reviewable. Implementations bump the vendored file deliberately. Offline builds still work from the vendored copy.
