VERSION ?= dev

.PHONY: build build-frontend build-go dist-stub test clean

dist-stub:
	@mkdir -p internal/master/dist
	@test -f internal/master/dist/index.html || printf '<!doctype html><title>mcui</title>' > internal/master/dist/index.html

build-frontend:
	cd frontend && pnpm install --frozen-lockfile && pnpm run build

build-go: dist-stub
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.MasterVersion=$(VERSION)" -o bin/mcui-master ./cmd/master
	@for arch in amd64 arm64; do \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags="-s -w -X github.com/hurried9326/mcui/internal/agent/tunnel.AgentVersion=$(VERSION)" -o bin/mcui-agent-linux-$$arch ./cmd/agent || exit 1; \
	done

build: build-frontend build-go

test: build-frontend
	go test -race ./...

clean:
	rm -rf bin internal/master/dist/assets internal/master/dist/index.html internal/master/dist/favicon.svg internal/master/dist/favicon.ico internal/master/dist/apple-touch-icon.png
