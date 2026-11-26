.PHONY: test build build-control build-agent test-worker build-worker

test:
	go test ./...

build:
	bash scripts/build-all.sh

build-control:
	go build -o bin/orbit-console-control ./cmd/control

build-agent:
	go build -o bin/orbit-console-agent ./cmd/agent

test-worker:
	mvn -f workers/hadoop-worker/pom.xml test

build-worker:
	mvn -f workers/hadoop-worker/pom.xml package
	install -m 0644 workers/hadoop-worker/target/hadoop-worker.jar bin/hadoop-worker.jar
