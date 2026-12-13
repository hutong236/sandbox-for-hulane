.PHONY: build test fmt vet check clean
build:
	mkdir -p bin
	go build -trimpath -o bin/sandboxd ./cmd/sandboxd
	go build -trimpath -o bin/sbxctl ./cmd/sbxctl
	go build -trimpath -o bin/sandbox-mcp ./cmd/sandbox-mcp
	go build -trimpath -o bin/sandbox-init ./cmd/sandbox-init
test:
	go test ./...
vet:
	go vet ./...
fmt:
	gofmt -w cmd internal
check:
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	go test -race ./...
clean:
	rm -rf bin
