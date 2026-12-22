package risk

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// Engine 盘前风控引擎，并发安全。
type Engine struct {
	limits   Limits
	mu       sync.Mutex
	accounts map[string]*Account
	buckets  map[string]*bucket
	now      func() time.Time
}

// NewEngine 创建风控引擎。
func NewEngine(limits Limits) *Engine {
	return &Engine{
		limits:   limits,
		accounts: make(map[string]*Account),
		buckets:  make(map[string]*bucket),
		now:      time.Now,
	}
}

// RegisterAccount 注册或更新账户状态。
func (e *Engine) RegisterAccount(id string, acct Account) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.accounts[id] = cloneAccount(acct)
}

// SetKillSwitch 开关账户强平/熔断开关。
func (e *Engine) SetKillSwitch(id string, on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if acct, ok := e.accounts[id]; ok {
		acct.KillSwitch = on
	}
}

// PositionQty 返回账户某币种带符号持仓数量。
func (e *Engine) PositionQty(accountID, symbol string) float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	acct, ok := e.accounts[accountID]
	if !ok {
		return 0
	}
	if p := acct.Positions[symbol]; p != nil {
		return p.Qty
	}
	return 0
}

// CheckOrder 执行盘前风控校验，不修改账户持仓。
// market 为对应币种行情快照，实际服务中由行情服务提供。
func (e *Engine) CheckOrder(req OrderRequest, market Market) Decision {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !validOrder(req) {
		return reject(CodeInvalidOrder, "invalid order parameters")
	}
	if market.Symbol != req.Symbol || !positiveFinite(market.MarkPrice) {
		return reject(CodeInvalidOrder, "market price unavailable")
	}
	acct, ok := e.accounts[req.AccountID]
	if !ok {
		return reject(CodeUnknownAccount, "account not found")
	}
	if acct.KillSwitch {
		return reject(CodeKillSwitch, "account kill switch is on")
	}

	now := e.now()
	if !e.allowRate(acct, req.AccountID, now) {
		return reject(CodeRateLimited, "order rate limit exceeded")
	}

	if !withinPriceBand(req, market, e.limits.PriceBandPct) {
		return reject(CodePriceBand, fmt.Sprintf("price deviates more than %.2f%% from mark price", e.limits.PriceBandPct*100))
	}

	notional := req.Qty * effectivePrice(req, market)
	if e.limits.MaxOrderQty > 0 && req.Qty > e.limits.MaxOrderQty {
		return reject(CodeOrderQtyLimit, fmt.Sprintf("order qty exceeds limit %.8g", e.limits.MaxOrderQty))
	}
	if e.limits.MaxOrderNotional > 0 && notional > e.limits.MaxOrderNotional {
		return reject(CodeOrderNotionalLimit, fmt.Sprintf("order notional exceeds limit %.8g", e.limits.MaxOrderNotional))
	}

	current := e.positionQty(acct, req.Symbol)
	projected, ok := projectPosition(current, req)
	if !ok {
		return reject(CodeReduceOnlyViolation, "reduce-only order would open or flip position")
	}
	if limit, exists := e.limits.MaxPositionQty[req.Symbol]; exists && math.Abs(projected) > limit {
		return reject(CodePositionLimit, fmt.Sprintf("projected position %.8g exceeds limit %.8g", projected, limit))
	}

	if !e.hasMargin(acct, req.Symbol, projected, market.MarkPrice) {
		return reject(CodeMarginInsufficient, "insufficient margin")
	}
	if e.limits.MaxDailyLossPct > 0 && acct.Equity > 0 && acct.DailyPnL <= -acct.Equity*e.limits.MaxDailyLossPct {
		return reject(CodeDailyLossLimit, "daily loss limit reached")
	}

	return Decision{Allowed: true, Code: CodeOK, Reason: "ok"}
}

// RecordFill 记录成交，更新账户持仓与开仓均价。
func (e *Engine) RecordFill(accountID, symbol string, side Side, qty, price float64) {
	if qty <= 0 || price <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	acct, ok := e.accounts[accountID]
	if !ok {
		return
	}
	if acct.Positions == nil {
		acct.Positions = make(map[string]*Position)
	}
	p := acct.Positions[symbol]
	if p == nil {
		p = &Position{}
		acct.Positions[symbol] = p
	}

	delta := qty
	if side == SideSell {
		delta = -qty
	}
	old := p.Qty
	next := old + delta
	switch {
	case old == 0 || sameSign(old, delta):
		// 新开仓或加仓，更新加权均价。
		p.AvgPrice = (math.Abs(old)*p.AvgPrice + qty*price) / (math.Abs(old) + qty)
	case sameSign(next, old) || next == 0:
		// 减仓或平仓，均价不变。
	default:
		// 反手，按新方向数量重置均价。
		p.AvgPrice = price
	}
	p.Qty = normalizeZero(next)
}

func cloneAccount(acct Account) *Account {
	out := &Account{
		Equity:     acct.Equity,
		DailyPnL:   acct.DailyPnL,
		KillSwitch: acct.KillSwitch,
		Positions:  make(map[string]*Position, len(acct.Positions)),
	}
	for sym, p := range acct.Positions {
		if p != nil {
			cp := *p
			out.Positions[sym] = &cp
		}
	}
	return out
}

func validOrder(req OrderRequest) bool {
	if req.AccountID == "" || req.Symbol == "" {
		return false
	}
	if req.Side != SideBuy && req.Side != SideSell {
		return false
	}
	if req.OrderType != OrderTypeLimit && req.OrderType != OrderTypeMarket {
		return false
	}
	if !positiveFinite(req.Qty) {
		return false
	}
	if req.OrderType == OrderTypeLimit && !positiveFinite(req.Price) {
		return false
	}
	return true
}

func positiveFinite(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

func withinPriceBand(req OrderRequest, market Market, bandPct float64) bool {
	if bandPct <= 0 || market.MarkPrice <= 0 {
		return true
	}
	price := effectivePrice(req, market)
	dev := math.Abs(price-market.MarkPrice) / market.MarkPrice
	return dev <= bandPct+1e-12
}

func effectivePrice(req OrderRequest, market Market) float64 {
	if req.OrderType == OrderTypeMarket {
		if market.BestBid > 0 && market.BestAsk > 0 && req.Side == SideBuy {
			return market.BestAsk
		}
		if market.BestBid > 0 && req.Side == SideSell {
			return market.BestBid
		}
		return market.MarkPrice
	}
	return req.Price
}

func projectPosition(current float64, req OrderRequest) (float64, bool) {
	delta := req.Qty
	if req.Side == SideSell {
		delta = -req.Qty
	}
	if !req.ReduceOnly {
		return current + delta, true
	}
	if current == 0 || sameSign(current, delta) {
		return 0, false
	}
	// Reduce-only 单不能超过当前持仓，防止反向开仓。
	if req.Qty > math.Abs(current) {
		return 0, false
	}
	return current + delta, true
}

func (e *Engine) positionQty(acct *Account, symbol string) float64 {
	if p := acct.Positions[symbol]; p != nil {
		return p.Qty
	}
	return 0
}

func (e *Engine) hasMargin(acct *Account, symbol string, projectedPos, markPrice float64) bool {
	if e.limits.MaxLeverage <= 0 {
		return true
	}
	// 简化模型：只校验当前币种所需初始保证金。
	required := math.Abs(projectedPos) * markPrice / e.limits.MaxLeverage
	return acct.Equity >= required-1e-9
}

func (e *Engine) allowRate(acct *Account, accountID string, now time.Time) bool {
	rate := e.limits.MaxOrdersPerSecond
	if rate <= 0 {
		return true
	}
	burst := e.limits.RateLimitBurst
	if burst <= 0 {
		burst = rate
	}
	b, ok := e.buckets[accountID]
	if !ok {
		b = &bucket{tokens: burst, last: now}
		e.buckets[accountID] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(burst, b.tokens+elapsed*rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func sameSign(a, b float64) bool {
	return (a > 0 && b > 0) || (a < 0 && b < 0)
}

func normalizeZero(v float64) float64 {
	if math.Abs(v) < 1e-12 {
		return 0
	}
	return v
}

func reject(code, reason string) Decision {
	return Decision{Allowed: false, Code: code, Reason: reason}
}
