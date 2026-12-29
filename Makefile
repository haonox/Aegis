.DEFAULT_GOAL := build

CONFIG ?= configs/aegis.yaml

.PHONY: build run demo check-config fmt fmt-check vet test race bench check

build:
	@go build -trimpath -o bin/aegis ./cmd/aegis

run: build
	@./bin/aegis -config "$(CONFIG)"

demo:
	go test -count=1 -v -run '^(TestToolRoute|TestUpstreamFailures|TestClientCancellation)$$' ./internal/server

check-config: build
	./bin/aegis -config "$(CONFIG)" -check-config

fmt:
	go fmt ./...

fmt-check:
	@files="$$(gofmt -l .)" || exit 1; \
	if [ -n "$$files" ]; then echo "Run make fmt on:"; echo "$$files"; exit 1; fi

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

bench:
	go test -run='^$$' -bench=. -benchmem ./...

check: fmt-check vet test race check-config
	go mod tidy -diff
	go mod verify
	./bin/aegis -version
