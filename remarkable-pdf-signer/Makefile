VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
ARM64_ENV := CGO_ENABLED=0 GOOS=linux GOARCH=arm64

.PHONY: all build arm64 test vet fmt deploy clean

all: vet test arm64

## build: build rmsign for the host (for local testing of sign/verify)
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o build/rmsign ./cmd/rmsign

## arm64: build the static binary for the reMarkable Paper Pro
arm64:
	$(ARM64_ENV) go build -trimpath -ldflags "$(LDFLAGS)" -o build/rmsign-arm64 ./cmd/rmsign

## test: run unit tests
test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

## deploy: build and install on the device (RM_HOST=10.11.99.1 by default)
deploy:
	./scripts/deploy.sh

clean:
	rm -rf build
