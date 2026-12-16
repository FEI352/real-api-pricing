# real-api-pricing — Go engine + Python data pipeline + web site

SHELL := /bin/bash
ROOT := $(CURDIR)
GO ?= go
PY ?= $(ROOT)/.venv/bin/python
BIN := $(ROOT)/bin/realplan
ARGS ?=

.PHONY: build-go test-go sync-aa check web deploy

build-go:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/realplan

test-go:
	$(GO) test ./...

sync-aa: build-go
	$(BIN) sync-aa $(ARGS)

check: build-go
	$(BIN) check

web:
	npm --prefix web run data
	npm --prefix web run build

deploy:
	$(PY) scripts/cli.py update
