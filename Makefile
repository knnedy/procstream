.PHONY: build run dev test check golden install clean

# Pure Go, like the release builds.
export CGO_ENABLED=0

# Build bin/procstream from the current code.
build:
	go build -o bin/procstream ./cmd/procstream

# Build, then run it.
run: build
	./bin/procstream

# Run the current code without building a binary.
dev:
	go run ./cmd/procstream

test:
	go vet ./... && CGO_ENABLED=1 go test -race ./...

# Everything to pass before a commit: format, vet and tests, plus macOS and Windows builds.
check:
	test -z "$$(gofmt -l cmd internal)" || (gofmt -l cmd internal; exit 1)
	go vet ./...
	go test -count=1 ./...
	GOOS=darwin go vet ./...
	GOOS=windows go vet ./...
	GOOS=darwin GOARCH=arm64 go build -o /dev/null ./cmd/procstream
	GOOS=windows go build -o /dev/null ./cmd/procstream

# Rewrite the golden screens after an intended UI change; review the diff before committing.
golden:
	go test ./internal/tui -run Golden -update
	git diff --stat internal/tui/testdata/golden

# Put the binary on your PATH, replacing /usr/local/bin/procstream (asks for your password).
install: build
	sudo install -m 755 bin/procstream /usr/local/bin/procstream

clean:
	rm -rf bin dist
