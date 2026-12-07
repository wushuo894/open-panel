VERSION := $(shell cat VERSION 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.Version=$(VERSION)

.PHONY: ui sync-ui build build-all release run test clean

ui:
	cd open-panel-ui && pnpm install --frozen-lockfile && pnpm build

sync-ui:
	rm -rf web/dist
	mkdir -p web
	cp -R open-panel-ui/dist web/dist

build: sync-ui
	go build -ldflags "$(LDFLAGS)" -o bin/open-panel ./cmd/open-panel

build-all: ui build

release: ui sync-ui
	mkdir -p release
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o release/open-panel-linux-amd64 ./cmd/open-panel
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o release/open-panel-linux-arm64 ./cmd/open-panel

run: sync-ui
	go run -ldflags "$(LDFLAGS)" ./cmd/open-panel

test:
	go test -v ./...

clean:
	rm -rf bin web/dist
	mkdir -p web/dist
	touch web/dist/.gitkeep
