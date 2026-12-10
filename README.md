# TalkToBen API (Go)

Reference Go implementation of the TalkToBen HTTP API. Serves the public profile and streams chat replies grounded in approved career notes.

**Contract:** [`talktoben-openapi`](https://github.com/bensbuilds/talktoben-openapi) (vendored [`openapi.yaml`](openapi.yaml); CI checks drift)  
**UI:** [`talktoben.ai`](https://github.com/bensbuilds/talktoben.ai)  
**Python twin:** [`talktoben-api-python`](https://github.com/bensbuilds/talktoben-api-python)  
**Content:** private `talktoben-knowledge` repo → S3 (not in this repository)

Other language backends should implement the same OpenAPI and load the same S3 layout — do not fork the knowledge store per language.

## Prerequisites

- Go 1.27.3
- OpenAI API key for real replies (optional; without it the API uses a stub provider)
- Local content checkout **or** AWS credentials for the private knowledge bucket

## Run locally

Full stack steps: [`talktoben-openapi` local-dev](https://github.com/bensbuilds/talktoben-openapi/blob/main/docs/local-dev.md).

```powershell
$env:CONTENT_DIR = "C:\Repos\talktoben-knowledge"
$env:CORS_ALLOWED_ORIGIN = "http://localhost:3000,http://127.0.0.1:4200"
$env:CHAT_PROVIDER = "stub"   # or set OPENAI_API_KEY
go run ./cmd/server
```

Defaults: listen `:8080`. See `.env.example`.

```powershell
curl.exe http://localhost:8080/health
curl.exe http://localhost:8080/api/profile
curl.exe "http://localhost:8080/api/profile?for=example"
```

## Tests / lint

CI runs `gofmt`, `go vet`, `go run ./scripts/checkgodoc`, `golangci-lint`, tests, and a Schemathesis contract job against `openapi.yaml`. Locally (synthetic fixtures; `CONTENT_DIR` optional):

```powershell
gofmt -l .
go vet ./...
go run ./scripts/checkgodoc
# make lint   # golangci-lint
$env:CHAT_PROVIDER = "stub"
go test ./internal/...
make cover    # ./internal/... statement coverage (CI fails under 100%)
```

Quality bar: 100% statement coverage of `./internal/...` (exclude `cmd` mains), godoc on exports, golangci-lint clean. See `.cursor/skills/talktoben-api-go/`.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address |
| `CORS_ALLOWED_ORIGIN` | `http://localhost:3000` | Comma-separated exact browser origins (`*` rejected). Production allows `https://talktoben.ai`, `https://angular.talktoben.ai`, and `https://docs.talktoben.ai`. |
| `CHAT_PROVIDER` | auto | `openai` or `stub` |
| `OPENAI_API_KEY` | | Required for OpenAI provider |
| `CONTENT_DIR` | | Local knowledge root (profile.json, knowledge/, audiences/) |
| `CONTENT_S3_BUCKET` | | Production content bucket |
| `CONTENT_POLL_SECONDS` | `60` | How often the API checks the bucket's `manifest.json` for new content (10 to 3600) |
| `AWS_REGION` | | Required with S3 |
| `ASK_BEN_LOG_PATH` | `data/ask-ben.jsonl` | JSONL log for "Send this question to the real Ben" (question and reply) |
| `ASK_BEN_WEBHOOK_URL` | | Optional webhook that receives the same Ask Ben payload |
| `CHAT_QUESTION_LOG_PATH` | `data/chat-questions.jsonl` | JSONL log of the latest question from each chat turn, not the transcript |
| `RATE_LIMIT_TABLE` | | DynamoDB table for the shared per-address counter. Empty uses an in-process counter (10 chats/minute, 30 chats/5 minutes, 3 Ask Ben/hour, 5 role overlays/hour). |

## Deploy

Amazon ECS Express Mode. See [`docs/deploy.md`](docs/deploy.md).
