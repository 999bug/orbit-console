.PHONY: test build build-control build-agent test-worker build-worker

WORKER_PROFILES := apache cdh6 cdp7 fi6.5.1

test:
	go test ./...

build:
	bash scripts/build-all.sh

build-control:
	go build -o bin/orbit-console-control ./cmd/control

build-agent:
	go build -o bin/orbit-console-agent ./cmd/agent

test-worker:
	for profile in $(WORKER_PROFILES); do \
		mvn -f workers/hadoop-worker/pom.xml test -P $$profile || exit 1; \
	done

build-worker:
	for profile in $(WORKER_PROFILES); do \
		mvn -f workers/hadoop-worker/pom.xml package -P $$profile || exit 1; \
		install -m 0644 workers/hadoop-worker/target/hadoop-worker.jar bin/hadoop-worker-$$profile.jar || exit 1; \
	done
	install -m 0644 bin/hadoop-worker-apache.jar bin/hadoop-worker.jar
