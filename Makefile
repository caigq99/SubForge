.PHONY: build test run

build:
	go build -o bin/subforge ./cmd/subforge

test:
	go test ./...

run:
	go run ./cmd/subforge
