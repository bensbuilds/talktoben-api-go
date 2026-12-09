# Deploy TalkToBen API (Go)

| Piece | Host | Public URL |
| --- | --- | --- |
| This repo | Amazon ECS Express Mode | `https://api.talktoben.ai` |
| UI | [`talktoben.ai`](https://github.com/bensbuilds/talktoben.ai) | `https://talktoben.ai` |

Express fallback while DNS cutover completes:  
`https://ta-6963d15ec9a74f99817cc152ca13b4b9.ecs.us-east-2.on.aws`

## Build

```powershell
docker build -t talktoben-api .
```

## Runtime env / secrets

| Env / secret | Value |
| --- | --- |
| `PORT` | `8080` |
| `CORS_ALLOWED_ORIGIN` | `https://talktoben.ai,https://angular.talktoben.ai,https://docs.talktoben.ai` (comma-separated exact origins; `*` rejected) |
| `CHAT_PROVIDER` | `openai` |
| `LOG_FORMAT` | `json` |
| `OPENAI_API_KEY` | Secrets Manager `talktoben/openai` → JSON key `OPENAI_API_KEY` |
| `CONTENT_S3_BUCKET` | `talktoben-knowledge-513594860898-us-east-2` |
| `AWS_REGION` | `us-east-2` |
| `RATE_LIMIT_TABLE` | `talktoben-rate-limit` |

Task role `talktoben-api-task-role` needs `s3:GetObject` / `s3:ListBucket` on that bucket and `dynamodb:UpdateItem` on `talktoben-rate-limit`. Apply the infra change that creates the table before this env var is set. A missing table lets chat continue and refuses Ask Ben.

Private content: [`bensbuilds/talktoben-knowledge`](https://github.com/bensbuilds/talktoben-knowledge) → S3 via Actions.

Health check: `GET /health`.

Custom domain: Route 53 + ACM on the shared Express ALB (host header `api.talktoben.ai`). See the UI [`docs/deploy.md`](https://github.com/bensbuilds/talktoben.ai/blob/main/docs/deploy.md) cutover checklist.

GitHub Actions OIDC role: `arn:aws:iam::513594860898:role/talktoben-github-actions-ecr`.
