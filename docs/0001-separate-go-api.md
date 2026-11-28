# ADR 0001: A separate Go API

## Status

Accepted

## Context

TalkToBen is a Next.js site and a Go service in one repository. The site could call OpenAI from a Route Handler instead. The project exists to practice Go, and a later resume site should be able to use the same profile and chat contract.

## Decision

The browser and the Next.js server call a Go HTTP API. That API does not import Next.js and does not know how the site is rendered. pnpm workspaces cover `apps/*` only. The Go module lives at `services/api`.

## Consequences

Two processes in local development, and later two deployments. API keys stay on the Go side. The website can be replaced without rewriting the API.
