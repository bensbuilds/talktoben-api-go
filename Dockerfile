# TalkToBen Go API — Amazon ECS Express Mode (or any container host).
# Profile, knowledge, and audiences load at runtime from S3 or CONTENT_DIR
# (private talktoben-knowledge repo). They are not baked into this image.
FROM golang:1.27.3-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/server /app/server
ENV PORT=8080
ENV LOG_FORMAT=json
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
