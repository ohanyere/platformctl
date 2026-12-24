export GOMAXPROCS=2
BINARY ?= ./platformctl
.PHONY: check-fmt check-integration smoke build test lint fmt run e2e demo-test
build:
	go build -p 1 -o "$(BINARY)" ./cmd
test:
	go test -race -p 1 ./...
lint: check-fmt
	go vet -p 1 ./...
	golangci-lint run --enable=errcheck,staticcheck,gosec,revive
fmt:
	gofmt -w cmd internal
run:
	go run -p 1 ./cmd $(ARGS)
e2e:
	go test -p 1 -tags integration -run TestKind -count=1 ./cmd

demo-test: build
	go test -p 1 -tags integration -run "^TestDemo$$" -count=1 ./cmd

check-fmt:
	@files=$$(gofmt -l cmd internal) || exit 1; if test -n "$$files"; then echo "$$files"; exit 1; fi

check-integration:
	go test -p 1 -tags integration -run '^$$' ./cmd

smoke: build
	sh -n scripts/demo.sh
	sh scripts/smoke.sh "$(BINARY)"
