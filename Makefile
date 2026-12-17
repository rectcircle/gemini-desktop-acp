BIN_DIR := bin
GO_BIN := $(BIN_DIR)/gemini-desktop-acp
AX_BIN := $(BIN_DIR)/gemini-ax-helper

.PHONY: all build build-go build-ax test clean install

all: build

build: build-go build-ax

build-go:
	@mkdir -p $(BIN_DIR)
	go build -o $(GO_BIN) ./cmd/gemini-desktop-acp

build-ax:
	@mkdir -p $(BIN_DIR)
	swiftc -O -framework AppKit -framework ApplicationServices native/ax_helper.swift -o $(AX_BIN)

test:
	go test -race -v ./...

clean:
	rm -rf $(BIN_DIR)

install: build
	./scripts/install.sh
