# ADR 0005: OpenAI Chat Completions for grounded chat

## Status

Accepted

## Context

Milestone 3 needs a real model behind `POST /api/chat`. The OpenAI Go SDK
offers Chat Completions and the newer Responses API. TalkToBen already
streams Server-Sent Events from a `Completer` interface. Career facts live
in approved Markdown files, not a vector database yet.

## Decision

Use OpenAI Chat Completions with streaming. Load the approved Markdown
bundle into the system prompt at process start. Keep `chat.Completer` as
the provider boundary so a later provider can replace OpenAI without
changing the HTTP contract. Default model is `gpt-4.1-mini`, overridable
with `OPENAI_MODEL`. Cap completion length with `OPENAI_MAX_OUTPUT_TOKENS`.

If `OPENAI_API_KEY` is absent, the process starts on the stub provider so
local UI work still runs. `CHAT_PROVIDER=openai` without a key fails startup.

## Consequences

Prompt size grows with the knowledge files. That is acceptable while the
notes fit in one prompt. Retrieval and pgvector wait until they do not.
Responses API can be reconsidered later if we need tool calling or other
platform features that Chat Completions does not cover as cleanly.
