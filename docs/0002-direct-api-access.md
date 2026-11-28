# ADR 0002: The browser calls the API directly

## Status

Accepted

## Context

The site could proxy `/api` through Next.js so the browser only talks to one origin. Chat will stream for as long as the model is producing tokens. A rewrite or serverless proxy in front of that stream can close it early.

## Decision

The browser calls the API origin directly. Locally that is `http://localhost:8080`. In production it will be `https://api.talktoben.ai`. CORS allows one configured origin. The landing page is a Server Component, so its profile fetch is server-to-server and does not use CORS.

## Consequences

Local and production use the same client path. The API URL is public, which is fine because it holds no secrets. Streaming work in later milestones must stay on this direct path.
