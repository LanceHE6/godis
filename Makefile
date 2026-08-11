VERSION = $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
BUILD_TIME = $(shell date -u +%Y-%m-%dT%H:%M:%S)
GIT_COMMIT = $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

LDFLAGS = -X godis/version.Version=$(VERSION) \
          -X godis/version.BuildTime=$(BUILD_TIME) \
          -X godis/version.GitCommit=$(GIT_COMMIT)

OUTPUT_DIR = build

.PHONY: all build clean test test-integration build-all docker-build benchmark cluster compare

# Docker 构建（自动注入版本、构建时间、Git Commit）
docker-build:
	docker build \
		--build-arg VERSION=$(VERSION) \
		--build-arg BUILD_TIME=$(BUILD_TIME) \
		--build-arg GIT_COMMIT=$(GIT_COMMIT) \
		-t godis:latest .

# Docker 运行
docker-run:
	docker run -d -p 6379:6379 -v godis-data:/data -v godis-logs:/logs --name godis godis:latest

# 默认构建（当前平台）
build:
	go build -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/godis .

# 本地构建并运行
run: build
	./$(OUTPUT_DIR)/godis --config ./etc/godis.yaml

# 交叉编译所有平台
build-all: build-linux-amd64 build-linux-arm64 build-darwin-amd64 build-darwin-arm64 build-windows-amd64

build-linux-amd64:
	@mkdir -p $(OUTPUT_DIR)
	GOOS=linux GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/godis-linux-amd64 .

build-linux-arm64:
	@mkdir -p $(OUTPUT_DIR)
	GOOS=linux GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/godis-linux-arm64 .

build-darwin-amd64:
	@mkdir -p $(OUTPUT_DIR)
	GOOS=darwin GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/godis-darwin-amd64 .

build-darwin-arm64:
	@mkdir -p $(OUTPUT_DIR)
	GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/godis-darwin-arm64 .

build-windows-amd64:
	@mkdir -p $(OUTPUT_DIR)
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(OUTPUT_DIR)/godis-windows-amd64.exe .

# 单元测试
test:
	@mkdir -p integration/reports
	go test -json -count=1 ./... > integration/reports/test-output.json; \
	EXIT=$$?; \
	PATH=$$PATH:$(shell go env GOPATH)/bin go-test-report -o integration/reports/test-report.html < integration/reports/test-output.json; \
	echo "=> integration/reports/test-report.html"; \
	exit $$EXIT

# 集成测试
test-integration:
	@mkdir -p integration/reports
	cd integration && go test -json -count=1 -v -timeout 120s > reports/integration-output.json; \
	EXIT=$$?; \
	PATH=$$PATH:$(shell go env GOPATH)/bin go-test-report -o reports/integration-report.html < reports/integration-output.json; \
	echo "=> integration/reports/integration-report.html"; \
	exit $$EXIT

# 性能压测
benchmark:
	@bash benchmark/run.sh

# 启动 3 节点本地集群
cluster:
	go build -o godis .
	-pkill -f "godis --config" 2>/dev/null; sleep 1
	./godis --config etc/godis-node1.yaml &>/dev/null &
	./godis --config etc/godis-node2.yaml &>/dev/null &
	./godis --config etc/godis-node3.yaml &>/dev/null &
	sleep 1
	@echo "Cluster started: ports 6381/6382/6383"
	@echo "Connect: redis-cli -c -p 6381"
	@echo "  Stop:  pkill -f 'godis --config'"

# 横向对比 Redis vs godis
compare:
	@bash benchmark/compare.sh 6379 6389

# 清理构建产物
clean:
	rm -rf $(OUTPUT_DIR)
