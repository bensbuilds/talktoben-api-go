# Agent notes — talktoben-api-go

- Follow `.cursor/rules/` and `.cursor/skills/talktoben-api-go/SKILL.md`.
- Content is never embedded; use `CONTENT_DIR` or `CONTENT_S3_BUCKET`.
- This is the OpenAPI reference; keep Python in parity when changing the contract.
- Quality: 100% statement coverage of `./internal/...` (exclude `cmd` mains; CI fails under 100%), godoc on exports (`go run ./scripts/checkgodoc`), `gofmt` / `go vet` / golangci-lint clean.
