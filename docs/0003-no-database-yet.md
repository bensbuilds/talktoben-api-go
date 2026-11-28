# ADR 0003: No database in the foundation

## Status

Accepted

## Context

PostgreSQL and pgvector are part of the long-term plan. Milestone 1 only serves a health check and a public profile. The profile is a JSON document Benjamin edits in the repo. Conversation history is not stored.

## Decision

The profile is embedded in the API binary from `internal/profile/profile.json`. There is no database client and no Docker Compose file. Add PostgreSQL when a feature needs durable state. Add a vector index only after the approved career notes no longer fit in one prompt.

## Consequences

Changing the profile requires restarting the API. That is acceptable while the document is small and reviewed in git. The site keeps working as a static shell when the API is down, and shows an error where the profile would be.
