# Kubelens 任务入口（just）
#   just            # 列出任务
#   just bootstrap  # 首次：初始化 mygo 原生项目骨架
#   just dev        # 开发模式（热重启）
# 等价目标同时提供在 Makefile 中。

set shell := ["sh", "-cu"]

default:
    @just --list

# ── 环境 ────────────────────────────────────────────────────────────

# 安装 mise 管理的工具链（Go / just）
toolchain:
    mise install
    mise ls --current

# 首次初始化 mygo 原生项目骨架；已初始化则跳过
# mygo init 只接受空目录，所以先生成到 .bootstrap 再搬进来。
bootstrap:
    @if [ -f go.mod ]; then echo "go.mod 已存在，跳过 bootstrap"; exit 0; fi
    rm -rf .bootstrap && mkdir -p .bootstrap
    go run github.com/egoist/mygo/cmd/mygo@latest init -template native -module github.com/xushc/kubelens -name Kubelens .bootstrap
    cp -R .bootstrap/. .
    rm -rf .bootstrap
    @echo "✓ 骨架完成；请检查 mygo.json 的 identifier / version"

# ── 开发 ────────────────────────────────────────────────────────────

# 开发模式：编译并热重启，改了 Go 代码自动重建
dev:
    go tool mygo dev

# 直接运行（不经过 mygo CLI）
run:
    go run .

# 构建安装包，产物在 build/：Windows 上先备好自签证书与更新密钥（build/signing/，
# 不进仓库），再签名 exe、dll 与安装包，最后核对签名者指纹
build:
    pwsh -NoProfile -File tools/build-signed.ps1

# 只要应用与安装包，不跑 NSIS 安装程序（用 -skip-installer）
build-app:
    pwsh -NoProfile -File tools/build-signed.ps1 -SkipInstaller

# 构建独立的 kubelens-mcp CLI（stdio MCP，产物在 build/）
build-mcp:
    mkdir -p build && go build -trimpath -ldflags "-s -w" -o build/ ./cmd/kubelens-mcp

# 只生成/查看自签代码签名证书（同事要导入的 .cer 也在 build/signing/）
signing-cert:
    pwsh -NoProfile -File tools/new-signing-cert.ps1

# 本地更新源：把 build/feed 里的更新文件用 HTTP 供出来，配合 KUBELENS_UPDATE_URL
feed:
    go run ./tools/feedserver -dir build/feed -addr 127.0.0.1:18080

# 检查本机开发环境（Go、编译器、签名工具等）
doctor:
    go tool mygo doctor

# ── 质量 ────────────────────────────────────────────────────────────

# 跑全部测试（视图测试无窗口，数据层用 fake clientset）
test:
    go test ./...

# 静态检查：标准 vet + mygo 的视图规则检查
vet:
    go vet ./...
    go tool mygo vet

# 格式化并整理依赖（会改文件）
fmt:
    gofmt -w .
    go mod tidy

# 只检查不改文件（CI 用）
fmt-check:
    @files=$(gofmt -l .); if [ -n "$files" ]; then echo "需要 gofmt："; echo "$files"; exit 1; fi
    @echo "gofmt 通过"

# CI 全量检查
ci: fmt-check vet test

# ── 清理 ────────────────────────────────────────────────────────────

clean:
    rm -rf build .mygo
