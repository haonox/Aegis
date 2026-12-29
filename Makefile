.DEFAULT_GOAL := build

CONFIG ?= configs/aegis.yaml

.PHONY: build run demo check-config fmt fmt-check vet test race bench baseline check acceptance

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

baseline:
	@printf 'revision: ' && git describe --always --dirty
	@go version
	go test -p 1 -run='^$$' -bench='^Benchmark(Authenticate|DecodeRequest|Resolve|Evaluate|TicketStages|Record)$$' -benchtime=500ms -count=3 -benchmem ./internal/...
	go test -run='^$$' -bench='^BenchmarkBaseline$$' -benchtime=10000x -count=3 -benchmem ./internal/server

acceptance: check demo
	test "$$(./bin/aegis -version)" = "aegis v0.1.0"
	./bin/aegis -check-config -config configs/tickets.yaml
	@for config in configs/auth.yaml configs/policy.yaml; do \
		AEGIS_SUPPORT_TOKEN=local-acceptance-only-0123456789-abcdef ./bin/aegis -check-config -config "$$config" || exit 1; \
	done
	go test -race -run='^$$' -bench='^BenchmarkBaseline$$' -benchtime=64x ./internal/server
