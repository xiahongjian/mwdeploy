VERSION ?= 0.1.0-dev
BIN ?= bin/mwdeploy
PLATFORM ?= linux-amd64
PKG_NAME = mwdeploy-$(VERSION)-$(PLATFORM)
PKG_DIR = dist/$(PKG_NAME)

.PHONY: all web build test lint clean smoke package package-split package-offline

all: build

web:
	cd web && npm install --no-audit --no-fund && npm run build
	rm -rf internal/webfs/dist
	cp -r web/dist internal/webfs/dist

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=$(VERSION)" -o $(BIN) ./cmd/mwdeploy

test:
	go test ./... -count=1

# 校验全部示例插件
lint:
	go run ./cmd/mwdeploy plugin validate ./examples/plugins/redis
	go run ./cmd/mwdeploy plugin validate ./examples/plugins/mysql
	go run ./cmd/mwdeploy plugin validate ./examples/plugins/nginx
	go run ./cmd/mwdeploy plugin validate ./examples/plugins/rabbitmq
	go run ./cmd/mwdeploy plugin validate ./examples/plugins/elasticsearch

# 本地冒烟：以假执行器模式启动
smoke:
	MWDEPLOY_EXECUTOR_MODE=fake MWDEPLOY_ADMIN_PASSWORD=admin12345 go run ./cmd/mwdeploy --addr :18080

# 发布包：二进制 + plugins/ + 配置样例 + README
# 用法：make web package（先构建前端，再打包）
package: build
	mkdir -p $(PKG_DIR)
	cp $(BIN) $(PKG_DIR)/
	rm -rf $(PKG_DIR)/plugins
	cp -r examples/plugins $(PKG_DIR)/plugins
	cp config.example.yaml README.md $(PKG_DIR)/
	tar -czf dist/$(PKG_NAME).tar.gz -C dist $(PKG_NAME)
	@echo "发布包: dist/$(PKG_NAME).tar.gz"

# 平台包与插件包分开打包（PowerShell Core）
package-split:
	pwsh ./build.ps1 -SkipWeb -Target linux-amd64 -PackagePlatform -PackagePlugins -Version $(VERSION)

# 离线全量包：含所有插件安装包缓存、systemd 单元、安装脚本与 SHA256SUMS
package-offline:
	pwsh ./build.ps1 -SkipWeb -PackageOffline -Version $(VERSION)

clean:
	rm -rf bin web/dist dist
