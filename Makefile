# Kubelens 任务入口（make）—— 与 justfile 等价
#   make            # 列出目标
#   make bootstrap  # 首次：初始化 mygo 原生项目骨架
#   make dev        # 开发模式（热重启）

SHELL := sh
.DEFAULT_GOAL := help

.PHONY: help toolchain bootstrap dev run build build-app build-mcp signing-cert feed doctor test vet fmt fmt-check ci clean

help: ## 列出所有目标
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-12s %s\n", $$1, $$2}'

toolchain: ## 安装 mise 管理的工具链（Go / just）
	mise install
	mise ls --current

bootstrap: ## 首次初始化 mygo 原生项目骨架（已初始化则跳过）
	@if [ -f go.mod ]; then echo "go.mod 已存在，跳过 bootstrap"; exit 0; fi; \
	rm -rf .bootstrap && mkdir -p .bootstrap && \
	go run github.com/egoist/mygo/cmd/mygo@latest init -template native -module github.com/xushc/kubelens -name Kubelens .bootstrap && \
	cp -R .bootstrap/. . && rm -rf .bootstrap && \
	echo "✓ 骨架完成；请检查 mygo.json 的 identifier / version"

dev: ## 开发模式（热重启）
	go tool mygo dev

run: ## 直接运行
	go run .

build: ## 构建安装包并签名（产物在 build/）
	pwsh -NoProfile -File tools/build-signed.ps1

build-app: ## 只要应用与安装包，不跑 NSIS 安装程序
	pwsh -NoProfile -File tools/build-signed.ps1 -SkipInstaller

build-mcp: ## 构建独立的 kubelens-mcp CLI（产物在 build/）
	mkdir -p build && go build -trimpath -ldflags "-s -w" -o build/ ./cmd/kubelens-mcp

signing-cert: ## 生成/查看自签代码签名证书
	pwsh -NoProfile -File tools/new-signing-cert.ps1

feed: ## 本地更新源（配合 KUBELENS_UPDATE_URL）
	go run ./tools/feedserver -dir build/feed -addr 127.0.0.1:18080

doctor: ## 检查本机开发环境
	go tool mygo doctor

test: ## 跑全部测试
	go test ./...

vet: ## 静态检查（go vet + mygo vet）
	go vet ./...
	go tool mygo vet

fmt: ## 格式化并整理依赖
	gofmt -w .
	go mod tidy

fmt-check: ## 只检查不改文件（CI 用）
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "需要 gofmt："; echo "$$files"; exit 1; fi
	@echo "gofmt 通过"

ci: fmt-check vet test ## CI 全量检查

clean: ## 清理构建产物
	rm -rf build .mygo
