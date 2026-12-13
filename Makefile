.PHONY: build test test-helper fmt vet check clean
build:
	mkdir -p bin
	go build -trimpath -o bin/sandboxd ./cmd/sandboxd
	go build -trimpath -o bin/sbxctl ./cmd/sbxctl
	go build -trimpath -o bin/sandbox-mcp ./cmd/sandbox-mcp
	go build -trimpath -o bin/sandbox-init ./cmd/sandbox-init
	go build -trimpath -o bin/sandbox-file-helper ./cmd/sandbox-file-helper
test:
	go test ./...
test-helper:
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s images/python -v
vet:
	go vet ./...
fmt:
	gofmt -w cmd internal
check:
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	go test -race ./...
	$(MAKE) test-helper
clean:
	rm -rf bin
