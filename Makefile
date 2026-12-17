# real-api-pricing — Go 1.24 engine + Rust helpers + Node 22 website

SHELL := /bin/bash
ROOT := $(CURDIR)
GO ?= go
BIN := $(ROOT)/bin/realplan
RS_BIN := $(ROOT)/bin/realplan-rs
ARGS ?=

.PHONY: build-go test-go build-rs test-rs build-adopted compute plot check sync-aa web deploy update

build-go:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/realplan

test-go:
	$(GO) test ./...

build-rs:
	cargo build --release --manifest-path rust/Cargo.toml
	cp rust/target/release/realplan-rs $(RS_BIN)

test-rs:
	cargo test --manifest-path rust/Cargo.toml

build-adopted: build-go
	$(BIN) build-adopted

compute: build-go
	$(BIN) compute

plot: build-go
	$(BIN) plot
	node scripts/render_svg.cjs
	$(BIN) publish

sync-aa: build-go
	$(BIN) sync-aa $(ARGS)

check: build-go
	$(BIN) check

web:
	npm --prefix web run build

deploy: build-go
	$(BIN) update

update: deploy
