# Bybit 面试工作区

这是用户准备 Bybit 技术面试（2026-12-22 17:00）的 AI 编程环境，也是面试现场编码的默认工作目录。

## 环境约定

- Python：使用 `/root/bybit/.venv/bin/python`（Python 3.14，已装 requests/httpx/aiohttp/websockets/fastapi/pydantic/pandas/numpy/pybit/pytest）。运行 Python 代码前先 `source .venv/bin/activate` 或直接调用 `.venv/bin/python`。
- Node.js：Node 22 + npm；全局有 `tsc`、`tsx`，可直接运行 TypeScript。
- Go：Go 1.26，GOPROXY 已配置为 `https://goproxy.cn,direct`。
- 自检：`make check`；Bybit 公共接口验证：`make smoke`。
- 不要将 `.env` 或真实 API Key 写入仓库或输出到终端。

## 常用命令

```bash
source .venv/bin/activate      # 激活虚拟环境
pytest -q                      # Python 测试
go test ./...                  # Go 测试
npm test / tsx file.ts         # Node/TS
```

## 协作提示

- 用户中文交流，回答用中文；代码与注释保持简洁。
- 面试时间有限，优先给出可运行的正确代码 + 关键复杂度/边界说明。
