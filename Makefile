GO ?= go
VERSION ?= 0.1.0-dev
LDFLAGS = -s -w -X main.version=$(VERSION)

# The dashboard speaks HTTP on loopback. Tailscale handles HTTPS for shared dashboards.
BUILD = $(GO) build -trimpath -tags nethttpomithttp2 -ldflags "$(LDFLAGS)"

.PHONY: build web test release clean

build: web
	$(BUILD) -o hangar ./cmd/hangar

web:
	cd web && pnpm install --frozen-lockfile && pnpm build

test:
	$(GO) vet ./...
	$(GO) test ./...
	cd web && pnpm install --frozen-lockfile && pnpm typecheck

# One static binary per system, each with the dashboard inside. With cgo, the Linux build
# would need the build machine's glibc or newer.
release: export CGO_ENABLED = 0
release: web
	GOOS=linux GOARCH=amd64 $(BUILD) -o dist/hangar-linux-amd64 ./cmd/hangar
	GOOS=linux GOARCH=arm64 $(BUILD) -o dist/hangar-linux-arm64 ./cmd/hangar
	GOOS=darwin GOARCH=arm64 $(BUILD) -o dist/hangar-macos-arm64 ./cmd/hangar
	GOOS=darwin GOARCH=amd64 $(BUILD) -o dist/hangar-macos-amd64 ./cmd/hangar
	GOOS=windows GOARCH=amd64 $(BUILD) -o dist/hangar-windows-amd64.exe ./cmd/hangar

clean:
	rm -rf hangar dist web/node_modules
