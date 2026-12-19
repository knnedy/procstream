.PHONY: build test run clean

build:
	go build -o bin/procstream ./cmd/procstream

test:
	go vet ./... && go test -race ./...

run: build
	./bin/procstream

clean:
	rm -rf bin dist
