# Bybit 风控服务（Go）

面向合约交易的盘前风控（Pre-Trade Risk Control）示例项目，提供规则引擎与 HTTP 服务。

## 功能

盘前校验（`POST /api/v1/orders/check`）：

- 基础参数校验（方向、类型、数量、价格）
- 账户强平/熔断开关（Kill Switch）
- 账户级令牌桶限流
- 价格带校验（相对 MarkPrice 偏离上限）
- 单笔最大数量 / 最大名义金额
- 持仓限额（含 Reduce-Only 语义校验）
- 初始保证金校验（`|持仓| * 价格 / 最大杠杆 <= Equity`）
- 日内最大亏损比例限制

其他接口：

- `POST /api/v1/fills`：记录成交，更新持仓与开仓均价
- `POST /api/v1/kill-switch`：开关账户强平开关
- `POST /api/v1/markets`：更新行情快照（演示用）
- `POST /api/v1/orders/evaluate`：按四层规则（USER_SYMBOL → USER → SYMBOL → GLOBAL）逐字段独立解析生效规则，并返回每笔订单的 `effectiveRules` 与接受/拒绝原因
- `GET /healthz`：健康检查

## 快速开始

```bash
make test        # 运行 Go 单元测试（带 race 检测）
make run         # 启动服务，默认 :8080
make build       # 构建 bin/riskd

# 校验一笔订单（演示账户 demo，初始权益 100,000）
curl -s -X POST localhost:8080/api/v1/orders/check \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"demo","symbol":"BTCUSDT","side":"Buy","order_type":"Limit","qty":0.5,"price":65000}'
# => {"allowed":true,"code":"OK","reason":"ok"}

# 触发价格带限制（偏离 5% 以上）
curl -s -X POST localhost:8080/api/v1/orders/check \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"demo","symbol":"BTCUSDT","side":"Buy","order_type":"Limit","qty":0.5,"price":70000}'
# => {"allowed":false,"code":"PRICE_BAND",...}
```

## 目录结构

```
cmd/riskd/main.go           HTTP 服务入口与演示配置
internal/risk/types.go      领域类型与风控参数
internal/risk/engine.go     风控引擎核心逻辑
internal/risk/engine_test.go 单元测试
internal/rules/types.go       层级规则输入/输出模型
internal/rules/evaluate.go    字段独立解析 + 订单校验
internal/rules/evaluate_test.go 规则解析与示例测试
```

### 四层规则要点

- 每个字段独立按 `USER_SYMBOL → USER → SYMBOL → GLOBAL` 查找第一个已配置值，命中即停止并记录 `source`
- `allowTrading` 只查 `USER_SYMBOL → USER → SYMBOL`（不查 GLOBAL），缺省 `true / DEFAULT`
- `allowMarket` 查四层，缺省 `true / DEFAULT`
- `maxOrderNotional` 查四层，无默认值，缺省不校验
- 拒绝原因可同时返回：`TRADING_DISABLED`、`MARKET_ORDER_DISABLED`、`MAX_ORDER_NOTIONAL_EXCEEDED`

## 说明

- 引擎内部用互斥锁保证并发安全，适合单机示例；生产环境可按账户分片或接入 Redis/规则引擎。
- 保证金校验为简化模型，仅计算当前币种所需初始保证金；生产环境应汇总全仓风险、资金费率与逐仓/全仓模式。
- 原有面试环境脚本（`scripts/`、`tests/`、`requirements.txt`、`.env.example`）保留未删除。
