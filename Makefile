.PHONY: all build run run-ui run-ui-web run-cli test test-race vet clean

COMMIT_HASH := $(shell git rev-parse --short HEAD)

DEBUG_BINARY_NAME=build/debug/monitor
RELEASE_BINARY_NAME=build/release/monitor

all: build

build:
	@mkdir -p build/debug
	go build -v -ldflags="-X 'main.commitHash=$(COMMIT_HASH)'" -o $(DEBUG_BINARY_NAME) ./cmd/recorder

build-release:
	@mkdir -p build/release
	go build -v -ldflags="-X 'main.commitHash=$(COMMIT_HASH)' -X 'main.runningMode=release'" -o $(RELEASE_BINARY_NAME) ./cmd/recorder


install: build-release
	cp ./$(RELEASE_BINARY_NAME) ~/apps/monitor

run-ui: build
	./$(DEBUG_BINARY_NAME) -mode ui -users ~/users.toml

run-ui-web: build
	./$(DEBUG_BINARY_NAME) -mode ui-web -users ~/users.toml

run-cli: build
	./$(DEBUG_BINARY_NAME) -mode cli -users ~/users.toml

test:
	go test -v ./...

test-race:
	go test -v -race ./...

vet:
	go vet ./...

clean:
	rm -rf build/
