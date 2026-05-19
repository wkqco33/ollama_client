SHELL := /bin/bash

APP_NAME := ollama-client
BUILD_DIR := build
BIN_PATH := $(BUILD_DIR)/$(APP_NAME)

PREFIX ?= ${HOME}/.local
BINDIR ?= $(PREFIX)/bin
DESTDIR ?=
INSTALL_PATH := $(DESTDIR)$(BINDIR)/$(APP_NAME)

VERSION ?= 0.1.0
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -X 'ollama_client/internal/buildinfo.Version=$(VERSION)' \
	-X 'ollama_client/internal/buildinfo.Commit=$(COMMIT)' \
	-X 'ollama_client/internal/buildinfo.Date=$(DATE)'

.PHONY: help build rebuild clean test install uninstall fmt run release dist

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
	@echo "  make release    - 여러 플랫폼용 크로스 빌드"
	@echo "  make dist       - 릴리스용 압축 파일 생성"
	@echo "  make changelog  - 최근 커밋 기반 릴리스 노트 생성"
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

PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
release:
	@mkdir -p $(BUILD_DIR)/bin
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; \
		arch=$${platform#*/}; \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		output=$(BUILD_DIR)/bin/$(APP_NAME)-$${os}-$${arch}$${ext}; \
		echo "Building for $${os}/$${arch}..."; \
		GOOS=$${os} GOARCH=$${arch} go build -ldflags="$(LDFLAGS)" -o $${output} .; \
	done

dist: release
	@mkdir -p $(BUILD_DIR)/dist
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; \
		arch=$${platform#*/}; \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		bin=$(APP_NAME)-$${os}-$${arch}$${ext}; \
		echo "Packaging for $${os}/$${arch}..."; \
		tar -C $(BUILD_DIR)/bin -czf $(BUILD_DIR)/dist/$(APP_NAME)-$(VERSION)-$${os}-$${arch}.tar.gz $${bin}; \
	done

changelog:
	@echo "# Release Notes ($(VERSION))" > CHANGELOG.md
	@echo "Date: $$(date -u +'%Y-%m-%d')" >> CHANGELOG.md
	@echo "" >> CHANGELOG.md
	@echo "## Changes" >> CHANGELOG.md
	@git log --pretty=format:"* %s" -n 20 >> CHANGELOG.md
	@echo "" >> CHANGELOG.md
	@echo "Changelog generated to CHANGELOG.md"
