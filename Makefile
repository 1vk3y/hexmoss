HOST_ARCH := $(shell uname -m)
ifeq ($(HOST_ARCH),arm64)
GOARCH_NATIVE := arm64
else
GOARCH_NATIVE := amd64
endif

BIN_DIR ?= $(HOME)/.local/bin
VERSION ?= v0.8.0

.PHONY: test test-race build-cli install-cli build-app install

test:
	CGO_ENABLED=0 go vet ./...
	CGO_ENABLED=0 go test -count=1 ./...

test-race:
	CC=/usr/bin/clang go test -race ./...

build-cli:
	GOOS=darwin GOARCH=$(GOARCH_NATIVE) CGO_ENABLED=1 CC="/usr/bin/clang -mmacosx-version-min=13.0" go build -ldflags "-X main.Version=$(VERSION)" -o ./bin/hexmoss ./cmd/hexmoss
	file ./bin/hexmoss

install-cli:
	mkdir -p $(BIN_DIR)
	GOOS=darwin GOARCH=$(GOARCH_NATIVE) CGO_ENABLED=1 CC="/usr/bin/clang -mmacosx-version-min=13.0" go build -ldflags "-X main.Version=$(VERSION)" -o $(BIN_DIR)/hexmoss ./cmd/hexmoss
	file $(BIN_DIR)/hexmoss

build-app:
	./macos/build.sh

install: install-cli
	./macos/install.sh --autostart
