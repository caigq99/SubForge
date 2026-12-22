.PHONY: build test run acceptance

build:
	go build -o bin/subforge ./cmd/subforge

test:
	go test ./...

run:
	go run ./cmd/subforge

acceptance:
	./scripts/acceptance.sh
