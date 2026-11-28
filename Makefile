VERSION ?= 0.1.0-dev
BIN ?= bin/mwdeploy

.PHONY: all web build test lint clean smoke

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

clean:
	rm -rf bin web/dist
