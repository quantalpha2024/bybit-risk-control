# Bybit 风控项目代码梳理

## 1. 项目概览

本项目是一个用 Go 编写的合约交易风控服务，包含两套核心能力：

1. **盘前风控引擎**（`internal/risk`）：对单笔订单做限流、价格带、下单规模、持仓、Reduce-Only、保证金、日内亏损等校验。
2. **四层生效规则引擎**（`internal/rules`）：按 `USER_SYMBOL → USER → SYMBOL → GLOBAL` 逐字段独立解析生效规则，并输出所有拒绝原因。

同时提供一个 HTTP 服务（`cmd/riskd`）将上述能力暴露为 JSON 接口。

项目结构：

```
.
├── cmd/riskd/main.go              HTTP 服务入口
├── internal/risk/
│   ├── types.go                   盘前风控领域模型
│   ├── engine.go                  盘前风控引擎
│   └── engine_test.go             风控引擎单元测试
├── internal/rules/
│   ├── types.go                   四层规则输入/输出模型
│   ├── evaluate.go                规则解析与订单校验
│   └── evaluate_test.go           规则解析单元测试
├── output.json                    示例订单校验输出结果
├── CODE.md                        本文档
├── README.md                      项目说明
├── go.mod                         Go 模块定义
└── Makefile                       常用构建/测试命令
```

---

## 2. 四层规则引擎（internal/rules）

### 2.1 生效规则查找原则

每个字段**独立**按以下顺序查找，命中的第一个已配置值即停止，不再叠加后续层级：

| 字段 | 查找顺序 | 全部缺省 |
| --- | --- | --- |
| `maxOrderNotional` | USER_SYMBOL → USER → SYMBOL → GLOBAL | 无默认值，不校验 |
| `allowMarket` | USER_SYMBOL → USER → SYMBOL → GLOBAL | `true`，来源 `DEFAULT` |
| `allowTrading` | USER_SYMBOL → USER → SYMBOL（不查 GLOBAL） | `true`，来源 `DEFAULT` |

### 2.2 数据结构

`internal/rules/types.go`：

- `LayerConfig`：单层规则配置，字段使用指针。`nil` 表示该层未配置该字段，需要继续向下查找。
  - `MaxOrderNotional *Decimal`
  - `AllowMarket *bool`
  - `AllowTrading *bool`
- `Input`：四层配置映射 + 待校验订单列表。
  - `UserSymbols map[userID]map[symbol]LayerConfig`
  - `Users map[userID]LayerConfig`
  - `Symbols map[symbol]LayerConfig`
  - `Global LayerConfig`
  - `Orders []Order`
- `Decimal`：自定义字符串类型，`UnmarshalJSON` 兼容 JSON 字符串与数字，同时保留原始文本用于输出和精确比较。
- `Rule[T]`：生效规则值 + 来源层级，输出为 `{"value": ..., "source": ...}`。
- `EffectiveRules`：一笔订单的三个生效字段；`MaxOrderNotional` 为指针且 `omitempty`，未配置时不输出。
- `OrderResult`：`orderId`、`status`、`reasons`、`effectiveRules`。

### 2.3 核心流程

入口为 `Evaluate(in Input) Output`，逐笔调用 `EvaluateOrder(cfg, order)`：

```
EvaluateOrder
 ├── ResolveEffectiveRules
 │    ├── resolveMaxOrderNotional  四层，无默认
 │    ├── resolveAllowMarket       四层，默认 true / DEFAULT
 │    └── resolveAllowTrading      三层（不查 GLOBAL），默认 true / DEFAULT
 └── 顺序校验全部条件，累积所有原因
      ├── allowTrading=false        → TRADING_DISABLED
      ├── MARKET 且 allowMarket=false → MARKET_ORDER_DISABLED
      └── 名义价值 > maxOrderNotional → MAX_ORDER_NOTIONAL_EXCEEDED
```

关键实现点：

1. **字段独立解析**：`ResolveEffectiveRules` 对每个字段分别调用独立的 `resolve*` 函数，不会因为某一字段命中而影响其他字段。
2. **命中即停**：`orderedLayers` 按优先级构造层列表，每个 `resolve*` 遍历到第一个非 `nil` 字段就返回该层的值及 `source`。
3. **不提前返回**：`EvaluateOrder` 依次判断三条规则，所有违反条件都会 append 到 `reasons`，所以多个原因可以同时返回；无原因为 `ACCEPTED`，`reasons` 保证输出空数组 `[]` 而不是 `null`。
4. **精确名义价值**：`exceedsNotional` 使用 `math/big.Rat` 解析并比较，避免浮点误差。
   - `LIMIT` 使用 `price × quantity`
   - `MARKET` 使用 `estimatedPrice × quantity`
   - 恰好等于上限不拒绝，仅严格大于才拒绝。

### 2.4 示例结果

示例输入与输出见 `output.json`：

- `o1`：同时触发 `TRADING_DISABLED`、`MARKET_ORDER_DISABLED`、`MAX_ORDER_NOTIONAL_EXCEEDED`
- `o2`：`allowTrading=false` 来源于 `USER`
- `o3`：`allowTrading=false` 来源于 `SYMBOL`
- `o4`：全部默认放行，`status=ACCEPTED`

---

## 3. 盘前风控引擎（internal/risk）

### 3.1 领域模型

`internal/risk/types.go`：

- `OrderRequest`：账户、币种、方向（Buy/Sell）、类型（Limit/Market）、数量、价格、Reduce-Only。
- `Market`：`MarkPrice`、`BestBid`、`BestAsk`。
- `Position`：带符号持仓数量与开仓均价（正数多仓、负数空仓）。
- `Account`：权益 `Equity`、日内盈亏 `DailyPnL`、强平开关 `KillSwitch`、各币种持仓。
- `Limits`：`MaxOrderQty`、`MaxOrderNotional`、`PriceBandPct`、`MaxPositionQty`、`MaxLeverage`、`MaxDailyLossPct`、`MaxOrdersPerSecond`、`RateLimitBurst`。
- `Decision`：`Allowed`、`Code`、`Reason`。
- 拒绝码常量：`INVALID_ORDER`、`UNKNOWN_ACCOUNT`、`KILL_SWITCH`、`RATE_LIMITED`、`PRICE_BAND`、`ORDER_QTY_LIMIT`、`ORDER_NOTIONAL_LIMIT`、`REDUCE_ONLY_VIOLATION`、`POSITION_LIMIT`、`MARGIN_INSUFFICIENT`、`DAILY_LOSS_LIMIT`。

### 3.2 Engine 结构

`internal/risk/engine.go` 中的 `Engine` 使用 `sync.Mutex` 保证并发安全，维护：

- `accounts map[string]*Account`：账户状态
- `buckets map[string]*bucket`：账户级令牌桶
- `now func() time.Time`：可替换时钟，便于单元测试

主要方法：

| 方法 | 作用 |
| --- | --- |
| `NewEngine(limits)` | 创建引擎 |
| `RegisterAccount(id, acct)` | 注册/更新账户状态（深拷贝持仓） |
| `SetKillSwitch(id, on)` | 开关账户强平开关 |
| `PositionQty(accountID, symbol)` | 查询带符号持仓 |
| `CheckOrder(req, market)` | 执行盘前校验，返回 `Decision` |
| `RecordFill(accountID, symbol, side, qty, price)` | 记录成交，更新持仓与加权均价 |

### 3.3 CheckOrder 校验顺序

1. 基础参数校验（账户、币种、方向、类型、正数且有限的 qty/price）
2. 行情校验（币种匹配且 MarkPrice 有效）
3. 账户存在性与 Kill Switch
4. 令牌桶限流
5. 价格带校验：限价单与 MarkPrice 偏离不超过 `PriceBandPct`
6. 单笔数量上限 `MaxOrderQty`
7. 单笔名义金额上限 `MaxOrderNotional`
8. Reduce-Only 语义（必须反向且不能超过现有持仓、不能开仓或反手）
9. 持仓限额 `MaxPositionQty`
10. 保证金：`|预计持仓| × MarkPrice / MaxLeverage <= Equity`（简化模型）
11. 日内亏损比例：`DailyPnL <= -Equity × MaxDailyLossPct` 时拒绝

### 3.4 成交记录逻辑

`RecordFill` 更新带符号持仓与开仓均价：

- 新开仓或加仓：按数量加权计算均价
- 减仓或平仓：均价不变
- 反手：数量变为新方向，均价重置为新成交价

---

## 4. HTTP 服务（cmd/riskd）

入口 `main.go` 使用标准库 `net/http`，默认监听 `:8080`，内部包含演示账户 `demo` 与 `BTCUSDT`/`ETHUSDT` 行情。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 |
| POST | `/api/v1/orders/check` | 盘前风控校验单笔订单 |
| POST | `/api/v1/fills` | 记录成交并返回最新持仓 |
| POST | `/api/v1/kill-switch` | 开关账户 Kill Switch |
| POST | `/api/v1/markets` | 更新行情快照（演示用） |
| POST | `/api/v1/orders/evaluate` | 四层规则批量校验并返回生效规则与原因 |

### 四层规则接口调用示例

```bash
curl -s -X POST localhost:8080/api/v1/orders/evaluate \
  -H 'Content-Type: application/json' \
  -d '{
    "userSymbols": {"vip1": {"BTCUSDT": {"maxOrderNotional": "50000", "allowMarket": false, "allowTrading": false}}},
    "users": {"blocked1": {"allowTrading": false}},
    "symbols": {"BTCUSDT": {"allowTrading": false}},
    "global": {"maxOrderNotional": "100000"},
    "orders": [
      {"orderId":"o1","userId":"vip1","symbol":"BTCUSDT","type":"MARKET","estimatedPrice":"30000","quantity":"2"}
    ]
  }'
```

输出结果保存在 `output.json`。

---

## 5. 测试覆盖

### internal/rules/evaluate_test.go

- `TestSampleOutput`：完整校验示例输入输出一致（含多原因同时返回）
- `TestFieldIndependentResolution`：三个字段分别命中不同层级，验证字段独立解析
- `TestAllowTradingIgnoresGlobal`：验证 `allowTrading` 不读取 GLOBAL，而 `allowMarket` 会读取 GLOBAL
- `TestMaxOrderNotionalMissingAndLimitOnly`：未配置名义金额不校验；`allowMarket=false` 只影响市价单
- `TestNotionalBoundaryAndPrecision`：等于上限放行、超过上限拒绝、小数精度比较
- `TestNumericJSONValuesAccepted`：兼容数字与字符串格式的金额输入

### internal/risk/engine_test.go

覆盖合法订单、非法参数、行情不匹配、未知账户、Kill Switch、价格带、数量/名义金额上限、持仓限额、Reduce-Only、保证金、日内亏损、限流与令牌桶恢复、成交记录与反手、市价单使用最优价计算名义金额等场景。

运行：

```bash
go test -race ./...
go vet ./...
make check
```
