# ADR 0005: OpenAI Chat Completions for grounded chat

## Status

Accepted

## Context

`POST /api/chat` streams Server-Sent Events from a `Completer` boundary. Career facts live in approved Markdown loaded into the system prompt — not a vector database yet.

## Decision

Use OpenAI Chat Completions with streaming. Build the system prompt from the knowledge bundle (+ optional audience guidance) at process start / request time. Keep `Completer` so another provider can replace OpenAI without changing the HTTP contract. Default model `gpt-4.1-mini` (`OPENAI_MODEL`), capped by `OPENAI_MAX_OUTPUT_TOKENS`.

If `OPENAI_API_KEY` is absent, start on the stub provider. `CHAT_PROVIDER=openai` without a key fails startup.

## Consequences

Prompt size grows with the knowledge files — acceptable while notes fit in one prompt. Retrieval / pgvector wait until they do not. Responses API can be reconsidered later for tools or other platform features.
