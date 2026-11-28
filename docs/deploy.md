# Deploy TalkToBen API (Go)

| Piece | Host | Notes |
| --- | --- | --- |
| This repo | Amazon ECS Express Mode | ECR `talktoben-api` |
| UI | [`talktoben.ai`](https://github.com/bensbuilds/talktoben.ai) | ECR `talktoben-web` |

## Build

```powershell
docker build -t talktoben-api .
```

## Runtime env / secrets

| Env / secret | Value |
| --- | --- |
| `PORT` | `8080` |
| `CORS_ALLOWED_ORIGIN` | Exact site origin (ECS web URL or `https://talktoben.ai`) |
| `CHAT_PROVIDER` | `openai` |
| `LOG_FORMAT` | `json` |
| `OPENAI_API_KEY` | Secrets Manager `talktoben/openai` → JSON key `OPENAI_API_KEY` |
| `CONTENT_S3_BUCKET` | `talktoben-knowledge-513594860898-us-east-2` |
| `AWS_REGION` | `us-east-2` |

Task role `talktoben-api-task-role` needs `s3:GetObject` / `s3:ListBucket` on that bucket.

Private content: [`bensbuilds/talktoben-knowledge`](https://github.com/bensbuilds/talktoben-knowledge) → S3 via Actions.

Health check: `GET /health`.

GitHub Actions OIDC role: `arn:aws:iam::513594860898:role/talktoben-github-actions-ecr`.
