.PHONY: test cover vet lint fmt ci

test:
	go test ./...

# Application packages only — cmd mains are excluded from the 100% bar.
cover:
	go test ./internal/... -coverprofile=coverage.out
	go tool cover -func=coverage.out

vet:
	go vet ./...

fmt:
	gofmt -w .
	go run golang.org/x/tools/cmd/goimports@latest -w .

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...

ci: vet lint cover
