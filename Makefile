.PHONY: test vet lint fmt ci

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .
	go run golang.org/x/tools/cmd/goimports@latest -w .

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...

ci: vet lint test
