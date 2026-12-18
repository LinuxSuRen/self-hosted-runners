SHELL := /bin/bash
.DEFAULT_GOAL := help

BACKEND_PORT ?= 8090
FRONTEND_PORT ?= 5190
HEALTH_PATH ?= /healthz
CONFIG ?= $(CURDIR)/config.yaml
PORT_DRIFT ?= true

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X github.com/LinuxSuRen/self-hosted-runners/server/internal/version.Version=$(VERSION) \
	-X github.com/LinuxSuRen/self-hosted-runners/server/internal/version.Commit=$(COMMIT) \
	-X github.com/LinuxSuRen/self-hosted-runners/server/internal/version.Date=$(BUILD_DATE)

.PHONY: help install dev build web-dist test lint check clean

help: ## 显示可用命令
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

install: ## 安装前后端依赖（幂等）
	cd server && go mod download
	cd web && pnpm install --frozen-lockfile

dev: ## 一条命令启动前后端，Ctrl-C 一起退出
	BACKEND_PORT=$(BACKEND_PORT) FRONTEND_PORT=$(FRONTEND_PORT) HEALTH_PATH=$(HEALTH_PATH) CONFIG=$(CONFIG) PORT_DRIFT=$(PORT_DRIFT) \
		bash scripts/dev.sh

web-dist: ## 构建前端并复制到后端内嵌目录
	cd web && pnpm build
	rm -rf server/internal/webdist/dist
	mkdir -p server/internal/webdist/dist
	cp -r web/dist/. server/internal/webdist/dist/
	touch server/internal/webdist/dist/.gitkeep

build: web-dist ## 构建内嵌前端的管理台二进制
	cd server && go build -trimpath -ldflags '$(LDFLAGS)' -o ../bin/runnerdeck ./cmd/server
	@echo "构建完成：bin/runnerdeck（$(VERSION)）"

test: ## 运行全部测试
	cd server && go test ./... -count=1
	cd web && pnpm test

lint: ## 静态检查
	@test -z "$$(gofmt -l server)" || (echo "以下 Go 文件未格式化："; gofmt -l server; exit 1)
	cd server && go vet ./...

check: lint test build ## CI 与提交前统一入口

clean: ## 清理构建产物与临时文件
	rm -rf bin web/dist .dev server/data
	find server/internal/webdist/dist -mindepth 1 ! -name .gitkeep -delete 2>/dev/null || true
