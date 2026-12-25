# syntax=docker/dockerfile:1

ARG GO_VERSION=1.26.12

FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder

WORKDIR /src
RUN npm install --global pnpm@10.34.9

COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./frontend/
RUN cd frontend && pnpm install --frozen-lockfile

COPY frontend/ ./frontend/
RUN mkdir -p internal/master/dist && cd frontend && pnpm run build

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go-base

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

ARG TARGETOS
ARG TARGETARCH
ARG AGENT_VERSION=dev

# Standalone Agent: BuildKit skips the frontend and Master stages.
FROM go-base AS agent-builder
COPY cmd/agent/ ./cmd/agent/
COPY internal/agent/ ./internal/agent/
COPY pkg/ ./pkg/
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X github.com/hurried9326/mcui/internal/agent/tunnel.AgentVersion=${AGENT_VERSION}" \
    -o /out/mcui-agent ./cmd/agent

FROM alpine:3.22 AS agent
RUN apk add --no-cache ca-certificates tzdata iproute2 nftables \
    && mkdir -p /etc/mcui-agent /var/lib/mcui-agent \
    && ln -s /var/lib/mcui-agent/cores/mita /var/lib/mita
COPY --from=agent-builder /out/mcui-agent /usr/local/bin/mcui-agent
ENTRYPOINT ["/usr/local/bin/mcui-agent"]

FROM go-base AS go-builder
COPY . .
COPY --from=frontend-builder /src/internal/master/dist/ ./internal/master/dist/
RUN mkdir -p /out/bin \
    && CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w -X main.MasterVersion=${AGENT_VERSION}" -o /out/mcui-master ./cmd/master \
    && for arch in amd64 arm64; do \
       CGO_ENABLED=0 GOOS=linux GOARCH=${arch} go build -trimpath -ldflags="-s -w -X github.com/hurried9326/mcui/internal/agent/tunnel.AgentVersion=${AGENT_VERSION}" -o /out/bin/mcui-agent-linux-${arch} ./cmd/agent || exit 1; \
    done

FROM alpine:3.22 AS runtime

ENV DOCKER_CONTAINER=true

RUN apk add --no-cache ca-certificates tzdata su-exec \
    && addgroup -S -g 10001 mcui \
    && adduser -S -D -H -u 10001 -G mcui mcui \
    && mkdir -p /app/bin /data \
    && chown -Rh mcui:mcui /data

WORKDIR /app
COPY --from=go-builder /out/mcui-master ./mcui-master
COPY --from=go-builder /out/bin/ ./bin/
COPY --chmod=0755 docker-entrypoint.sh ./docker-entrypoint.sh

EXPOSE 2053
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:2053/healthz >/dev/null 2>&1 || exit 1
ENTRYPOINT ["./docker-entrypoint.sh"]
CMD ["-addr", ":2053", "-db", "/data/mcui.db", "-bin-dir", "/app/bin"]
