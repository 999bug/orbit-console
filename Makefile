.PHONY: test build build-control build-agent

test:
	go test ./...

build:
	bash scripts/build-all.sh

build-control:
	go build -o bin/orbit-console-control ./cmd/control

build-agent:
	go build -o bin/orbit-console-agent ./cmd/agent
