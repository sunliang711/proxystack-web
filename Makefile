VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X proxystack-web/internal/version.Version=$(VERSION) \
	-X proxystack-web/internal/version.Commit=$(COMMIT) \
	-X proxystack-web/internal/version.Date=$(DATE)
NPM ?= npm

.PHONY: all web web-build gen build test e2e dist dist-bins dist-amd64 dist-arm64 dev-init dev-serve clean

all: web build

web-build:
	cd web && $(NPM) run build

web:
	cd web && $(NPM) ci && $(NPM) run build

# 重新生成 sqlc 查询代码和前端 API 类型。
gen:
	sqlc generate
	cd web && $(NPM) run gen:api

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/proxystack-web ./cmd/proxystack-web

test:
	go test ./...
	cd web && $(NPM) run typecheck

# 端到端测试：在 Debian 12 和 Ubuntu 24.04 的 systemd 容器中安装并跑完整流程（需要 Docker 和外网）。
e2e: web
	tests/e2e/run.sh

# 发布产物：裸二进制供 install.sh 和面板自更新下载，tar.gz 带 deploy 目录用于离线安装。
dist-amd64 dist-arm64:
	@set -e; \
	arch=$(patsubst dist-%,%,$@); \
	binary=proxystack-web-linux-$$arch; \
	package=proxystack-web-$(VERSION)-linux-$$arch; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$$binary ./cmd/proxystack-web; \
	mkdir dist/$$package; \
	cp dist/$$binary dist/$$package/proxystack-web; \
	cp -R deploy dist/$$package/deploy; \
	COPYFILE_DISABLE=1 tar -C dist -czf dist/$$package.tar.gz $$package; \
	rm -rf dist/$$package; \
	(cd dist && shasum -a 256 $$binary > $$binary.sha256 && shasum -a 256 $$package.tar.gz > $$package.tar.gz.sha256)

dist-bins:
	rm -rf dist
	mkdir -p dist
	$(MAKE) -j2 dist-amd64 dist-arm64

dist: web dist-bins

# 开发模式：实例目录 .dev，面板走 HTTP 监听 127.0.0.1:9090。
dev-init:
	go run ./cmd/proxystack-web --base-dir .dev init --listen 127.0.0.1 --port 9090

dev-serve:
	go run ./cmd/proxystack-web --base-dir .dev serve --dev

clean:
	rm -rf bin dist web/dist/assets web/dist/index.html
