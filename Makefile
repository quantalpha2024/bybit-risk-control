VENV := .venv
PY   := $(VENV)/bin/python
PIP  := $(VENV)/bin/pip

.PHONY: build test run fmt vet check env-check smoke venv clean

build:  ## 构建风控服务
	@go build -o bin/riskd ./cmd/riskd

test:  ## 运行 Go 单元测试
	@go test -race ./...

run:  ## 启动风控服务（默认 :8080）
	@go run ./cmd/riskd

fmt:  ## 格式化 Go 代码
	@gofmt -w cmd internal

vet:  ## 静态检查
	@go vet ./...

check: fmt vet test build

env-check:  ## 运行环境自检
	@bash scripts/check_env.sh

smoke:  ## 测试 Bybit 公共接口
	@$(PY) scripts/bybit_smoke.py

venv:  ## 重建 Python 虚拟环境
	python3 -m venv $(VENV) && $(PIP) install -q -r requirements.txt

clean:  ## 清理产物
	@rm -rf bin; find . -name __pycache__ -type d -not -path './.venv/*' -exec rm -rf {} + ; rm -rf .pytest_cache
