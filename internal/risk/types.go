package risk

import "time"

// Side 订单方向。
type Side string

const (
	SideBuy  Side = "Buy"
	SideSell Side = "Sell"
)

// OrderType 订单类型。
type OrderType string

const (
	OrderTypeLimit  OrderType = "Limit"
	OrderTypeMarket OrderType = "Market"
)

// OrderRequest 待校验的下单请求。
type OrderRequest struct {
	AccountID  string    `json:"account_id"`
	Symbol     string    `json:"symbol"`
	Side       Side      `json:"side"`
	OrderType  OrderType `json:"order_type"`
	Qty        float64   `json:"qty"`
	Price      float64   `json:"price"` // Limit 单必填；Market 单忽略
	ReduceOnly bool      `json:"reduce_only"`
}

// Market 合约行情快照。
type Market struct {
	Symbol    string  `json:"symbol"`
	MarkPrice float64 `json:"mark_price"`
	BestBid   float64 `json:"best_bid"`
	BestAsk   float64 `json:"best_ask"`
}

// Position 持仓（带符号，正数多仓，负数空仓）。
type Position struct {
	Qty      float64
	AvgPrice float64
}

// Account 账户风控状态。
type Account struct {
	Equity     float64              `json:"equity"`
	DailyPnL   float64              `json:"daily_pnl"`
	KillSwitch bool                 `json:"kill_switch"`
	Positions  map[string]*Position `json:"positions"`
}

// Limits 风控参数。
type Limits struct {
	MaxOrderQty        float64            `json:"max_order_qty"`
	MaxOrderNotional   float64            `json:"max_order_notional"`
	PriceBandPct       float64            `json:"price_band_pct"` // 相对 MarkPrice 的最大偏离比例
	MaxPositionQty     map[string]float64 `json:"max_position_qty"`
	MaxLeverage        float64            `json:"max_leverage"`
	MaxDailyLossPct    float64            `json:"max_daily_loss_pct"` // 相对 Equity 的日内最大亏损比例
	MaxOrdersPerSecond float64            `json:"max_orders_per_second"`
	RateLimitBurst     float64            `json:"rate_limit_burst"`
}

// Decision 风控决策结果。
type Decision struct {
	Allowed bool   `json:"allowed"`
	Code    string `json:"code"`
	Reason  string `json:"reason"`
}

// 风控拒绝码。
const (
	CodeOK                  = "OK"
	CodeInvalidOrder        = "INVALID_ORDER"
	CodeUnknownAccount      = "UNKNOWN_ACCOUNT"
	CodeKillSwitch          = "KILL_SWITCH"
	CodeRateLimited         = "RATE_LIMITED"
	CodePriceBand           = "PRICE_BAND"
	CodeOrderQtyLimit       = "ORDER_QTY_LIMIT"
	CodeOrderNotionalLimit  = "ORDER_NOTIONAL_LIMIT"
	CodeReduceOnlyViolation = "REDUCE_ONLY_VIOLATION"
	CodePositionLimit       = "POSITION_LIMIT"
	CodeMarginInsufficient  = "MARGIN_INSUFFICIENT"
	CodeDailyLossLimit      = "DAILY_LOSS_LIMIT"
)

// bucket 账户级令牌桶。
type bucket struct {
	tokens float64
	last   time.Time
}
