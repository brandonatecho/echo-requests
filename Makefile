.PHONY: all ui build test lint spec spec-check run
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/brandonatecho/echo-requests/internal/version.Version=$(VERSION)

all: ui build

ui:             ## build the web UI into web/dist (embedded by the Go binary)
	cd ui && pnpm install --frozen-lockfile && pnpm build
	touch web/dist/.gitkeep

build:           ## build ./dist/echo-requests
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/echo-requests ./cmd/echo-requests

test:            ## Go tests (incl. the offline OpenAPI contract test) and the UI lint and tests
	go test -race -count=1 ./...
	cd ui && pnpm lint && pnpm test

lint:
	golangci-lint run

spec:            ## refresh echoreq/testdata/echo-openapi-v2.json from Echo's published spec, then re-run the contract test
	python3 -I scripts/sync-openapi.py
	go test -count=1 ./echoreq

spec-check:      ## fail if the vendored spec is out of date with the live one
	python3 -I scripts/sync-openapi.py --check

run: ui build   ## the upload page on http://127.0.0.1:8090 (needs ECHO_KEY_NAME and ECHO_KEY)
	./dist/echo-requests serve
