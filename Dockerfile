# syntax=docker/dockerfile:1
FROM alpine:3.20

ARG TARGETARCH

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 orbit \
    && adduser -S -D -H -u 10001 -G orbit orbit \
    && mkdir -p /data \
    && chown -R orbit:orbit /data

WORKDIR /app

COPY --chmod=0755 bin/orbit-console-control-linux-${TARGETARCH} /app/orbit-console-control
COPY --chmod=0755 bin/orbit-console-agent-linux-amd64 /app/bin/orbit-console-agent-linux-amd64
COPY --chmod=0755 bin/orbit-console-agent-linux-arm64 /app/bin/orbit-console-agent-linux-arm64
COPY --chmod=0755 bin/orbit-console-agent-windows-amd64.exe /app/bin/orbit-console-agent-windows-amd64.exe
COPY bin/hadoop-worker-apache.jar /app/bin/hadoop-worker-apache.jar
COPY bin/hadoop-worker-cdh6.jar /app/bin/hadoop-worker-cdh6.jar
COPY bin/hadoop-worker-cdp7.jar /app/bin/hadoop-worker-cdp7.jar
COPY bin/hadoop-worker-fi6.5.1.jar /app/bin/hadoop-worker-fi6.5.1.jar
COPY bin/hadoop-worker.jar /app/bin/hadoop-worker.jar

ENV ORBITCONSOLE_LISTEN=0.0.0.0:8080 \
    ORBITCONSOLE_DATA_DIR=/data \
    ORBITCONSOLE_AGENT_BIN_DIR=/app/bin

VOLUME ["/data"]
EXPOSE 8080
USER orbit

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${ORBITCONSOLE_LISTEN##*:}/api/health" >/dev/null || exit 1

ENTRYPOINT ["/app/orbit-console-control"]
