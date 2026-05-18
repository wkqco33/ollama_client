SHELL := /bin/bash

APP_NAME := ollama-client
BUILD_DIR := build
BIN_PATH := $(BUILD_DIR)/$(APP_NAME)

PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
DESTDIR ?=
INSTALL_PATH := $(DESTDIR)$(BINDIR)/$(APP_NAME)

VERSION ?= 0.1.0
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -X 'ollama_client/internal/buildinfo.Version=$(VERSION)' \
	-X 'ollama_client/internal/buildinfo.Commit=$(COMMIT)' \
	-X 'ollama_client/internal/buildinfo.Date=$(DATE)'

.PHONY: help build rebuild clean test install uninstall fmt run

help:
	@echo "사용 가능한 대상:"
	@echo "  make build      - 바이너리 빌드"
	@echo "  make rebuild    - clean 후 다시 빌드"
	@echo "  make clean      - 빌드 산출물 삭제"
	@echo "  make test       - 테스트 실행"
	@echo "  make fmt        - gofmt 적용"
	@echo "  make install    - 바이너리 설치"
	@echo "  make uninstall  - 설치된 바이너리 삭제"
	@echo "  make run        - go run . 실행"
	@echo ""
	@echo "설치 경로:"
	@echo "  PREFIX=$(PREFIX)"
	@echo "  BINDIR=$(BINDIR)"
	@echo "  DESTDIR=$(DESTDIR)"

build:
	@mkdir -p $(BUILD_DIR)
	go build -ldflags="$(LDFLAGS)" -o $(BIN_PATH) .

rebuild: clean build

clean:
	rm -rf $(BUILD_DIR)

test:
	go test ./...

fmt:
	gofmt -w main.go cmd/*.go internal/*/*.go

install: build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 "$(BIN_PATH)" "$(INSTALL_PATH)"
	@echo "설치 완료: $(INSTALL_PATH)"

uninstall:
	rm -f "$(INSTALL_PATH)"
	@echo "삭제 완료: $(INSTALL_PATH)"

run:
	go run .
