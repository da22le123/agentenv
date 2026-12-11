# build: a static Linux binary in dist/agentenv (GOARCH defaults to this machine's; override: make build GOARCH=amd64)
GOARCH ?= $(shell go env GOARCH)

build:
	cd agentenv && CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -trimpath -ldflags='-s -w' -o ../dist/agentenv .

test:        # unit tests: seconds, needs git only
	cd agentenv && go vet ./... && go test -cover ./...

check: build # scripted end-to-end tests in containers with real Nix: minutes, no model
	tests/run.sh

.PHONY: build test check
