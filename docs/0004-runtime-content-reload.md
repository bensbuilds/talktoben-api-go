# ADR 0004: Reload content from S3 at runtime

## Status

Accepted

## Context

Each knowledge merge reached the live APIs only after a redeploy. The knowledge sync started an ECS rollout for both API services, so a one-line content edit waited on a full canary rollout. Uploading files to S3 was not enough on its own, because a running process holds its content in memory.

## Decision

When `CONTENT_S3_BUCKET` is set, each API checks `manifest.json` in that bucket every `CONTENT_POLL_SECONDS` (default 60, allowed 10 to 3600).

The knowledge sync writes `manifest.json` last, as `{"revision": "<commit sha>"}`. The manifest changes only after every content file has uploaded.

When the revision changes, the API reads the full content set and swaps it in. The manifest is read before and after the load. If it changes during the load, the load fails and the next poll retries, so the API never mixes two revisions.

A failed reload keeps serving the last good revision and logs an error.

Local `CONTENT_DIR` checkouts load once at startup and are not watched. Restart the API after editing them.

## Consequences

- Content edits reach the live APIs about one poll interval after the sync finishes. No redeploy is needed.
- Re-running the sync with unchanged content does nothing, because the revision is the same.
- A bad upload shows up in the logs (`content reload failed`) and does not take the site down.
- Go and Python implement the same behavior. Changes to the reload rules must land in both.

Supersedes the reload consequence in [ADR 0003](0003-no-database-yet.md).
