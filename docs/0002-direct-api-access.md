# ADR 0002: The browser calls the API directly

## Status

Accepted (updated)

## Context

The site could proxy `/api` through Next.js so the browser only talks to one origin. Chat streams SSE for as long as the model produces tokens. A rewrite or serverless proxy in front of that stream can close early.

## Decision

The browser calls the API origin directly (`NEXT_PUBLIC_API_BASE_URL`). Locally that is `http://localhost:8080`. Production today uses the ECS Express URL (custom domain `https://api.talktoben.ai` when DNS is wired). CORS allows one configured origin. The landing page is a Server Component, so its profile fetch is server-to-server and does not use CORS.

## Consequences

Local and production use the same client path. The API URL is public (no secrets). Streaming stays on this direct path.
