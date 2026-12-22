package risk

import (
	"testing"
	"time"
)

const (
	testSymbol = "BTCUSDT"
	testAcct   = "acct-1"
)

func testLimits() Limits {
	return Limits{
		MaxOrderQty:      10,
		MaxOrderNotional: 500_000,
		PriceBandPct:     0.05,
		MaxPositionQty:   map[string]float64{testSymbol: 10},
		MaxLeverage:      10,
		MaxDailyLossPct:  0.02,
	}
}

func testMarket() Market {
	return Market{Symbol: testSymbol, MarkPrice: 65_000, BestBid: 64_990, BestAsk: 65_010}
}

func newTestEngine(equity float64) *Engine {
	e := NewEngine(testLimits())
	e.RegisterAccount(testAcct, Account{Equity: equity})
	return e
}

func limitBuy(qty, price float64) OrderRequest {
	return OrderRequest{
		AccountID: testAcct,
		Symbol:    testSymbol,
		Side:      SideBuy,
		OrderType: OrderTypeLimit,
		Qty:       qty,
		Price:     price,
	}
}

func assertRejected(t *testing.T, d Decision, code string) {
	t.Helper()
	if d.Allowed {
		t.Fatalf("expected rejection %s, got allowed", code)
	}
	if d.Code != code {
		t.Fatalf("expected code %s, got %s (%s)", code, d.Code, d.Reason)
	}
}

func TestValidOrderAllowed(t *testing.T) {
	e := newTestEngine(100_000)
	d := e.CheckOrder(limitBuy(0.5, 65_000), testMarket())
	if !d.Allowed || d.Code != CodeOK {
		t.Fatalf("expected allowed, got %+v", d)
	}
}

func TestInvalidOrder(t *testing.T) {
	e := newTestEngine(100_000)
	cases := []OrderRequest{
		{AccountID: "", Symbol: testSymbol, Side: SideBuy, OrderType: OrderTypeLimit, Qty: 1, Price: 65_000},
		{AccountID: testAcct, Symbol: "", Side: SideBuy, OrderType: OrderTypeLimit, Qty: 1, Price: 65_000},
		{AccountID: testAcct, Symbol: testSymbol, Side: "Hold", OrderType: OrderTypeLimit, Qty: 1, Price: 65_000},
		{AccountID: testAcct, Symbol: testSymbol, Side: SideBuy, OrderType: "Stop", Qty: 1, Price: 65_000},
		{AccountID: testAcct, Symbol: testSymbol, Side: SideBuy, OrderType: OrderTypeLimit, Qty: 0, Price: 65_000},
		{AccountID: testAcct, Symbol: testSymbol, Side: SideBuy, OrderType: OrderTypeLimit, Qty: 1, Price: 0},
	}
	for i, req := range cases {
		d := e.CheckOrder(req, testMarket())
		if d.Allowed || d.Code != CodeInvalidOrder {
			t.Fatalf("case %d: expected INVALID_ORDER, got %+v", i, d)
		}
	}
}

func TestMarketMismatch(t *testing.T) {
	e := newTestEngine(100_000)
	d := e.CheckOrder(limitBuy(1, 65_000), Market{Symbol: "ETHUSDT", MarkPrice: 3_200})
	assertRejected(t, d, CodeInvalidOrder)
}

func TestUnknownAccount(t *testing.T) {
	e := newTestEngine(100_000)
	req := limitBuy(1, 65_000)
	req.AccountID = "missing"
	assertRejected(t, e.CheckOrder(req, testMarket()), CodeUnknownAccount)
}

func TestKillSwitch(t *testing.T) {
	e := newTestEngine(100_000)
	e.SetKillSwitch(testAcct, true)
	assertRejected(t, e.CheckOrder(limitBuy(1, 65_000), testMarket()), CodeKillSwitch)
}

func TestPriceBand(t *testing.T) {
	e := newTestEngine(100_000)
	assertRejected(t, e.CheckOrder(limitBuy(1, 68_500), testMarket()), CodePriceBand)
	if d := e.CheckOrder(limitBuy(1, 68_000), testMarket()); !d.Allowed {
		t.Fatalf("within 5%% band should be allowed, got %+v", d)
	}
}

func TestOrderSizeAndNotionalLimits(t *testing.T) {
	e := newTestEngine(1_000_000)
	assertRejected(t, e.CheckOrder(limitBuy(11, 65_000), testMarket()), CodeOrderQtyLimit)

	req := limitBuy(8, 65_000) // 520,000 > 500,000
	assertRejected(t, e.CheckOrder(req, testMarket()), CodeOrderNotionalLimit)
}

func TestPositionLimit(t *testing.T) {
	e := newTestEngine(1_000_000)
	e.RecordFill(testAcct, testSymbol, SideBuy, 8, 65_000)
	assertRejected(t, e.CheckOrder(limitBuy(3, 65_000), testMarket()), CodePositionLimit)
	if d := e.CheckOrder(limitBuy(2, 65_000), testMarket()); !d.Allowed {
		t.Fatalf("projected 10 should be allowed, got %+v", d)
	}
}

func TestReduceOnly(t *testing.T) {
	e := newTestEngine(1_000_000)

	// 无持仓时 reduce-only 被拒绝。
	req := limitBuy(1, 65_000)
	req.ReduceOnly = true
	assertRejected(t, e.CheckOrder(req, testMarket()), CodeReduceOnlyViolation)

	// 持有多仓时，反向平仓允许，同向或超额被拒绝。
	e.RecordFill(testAcct, testSymbol, SideBuy, 2, 65_000)
	sell := OrderRequest{
		AccountID: testAcct, Symbol: testSymbol, Side: SideSell,
		OrderType: OrderTypeLimit, Qty: 2, Price: 65_000, ReduceOnly: true,
	}
	if d := e.CheckOrder(sell, testMarket()); !d.Allowed {
		t.Fatalf("valid reduce-only should be allowed, got %+v", d)
	}
	tooBig := sell
	tooBig.Qty = 3
	assertRejected(t, e.CheckOrder(tooBig, testMarket()), CodeReduceOnlyViolation)
	sameSide := sell
	sameSide.Side = SideBuy
	assertRejected(t, e.CheckOrder(sameSide, testMarket()), CodeReduceOnlyViolation)

	// 空仓时卖出 reduce-only 同样被拒绝，买入允许。
	e2 := newTestEngine(1_000_000)
	e2.RecordFill(testAcct, testSymbol, SideSell, 3, 65_000)
	shortSell := sell
	assertRejected(t, e2.CheckOrder(shortSell, testMarket()), CodeReduceOnlyViolation)
	shortBuy := limitBuy(3, 65_000)
	shortBuy.ReduceOnly = true
	if d := e2.CheckOrder(shortBuy, testMarket()); !d.Allowed {
		t.Fatalf("reduce-only buy against short should be allowed, got %+v", d)
	}
}

func TestMarginCheck(t *testing.T) {
	e := newTestEngine(1_000)
	// 0.1 * 65000 / 10 = 650 <= 1000
	if d := e.CheckOrder(limitBuy(0.1, 65_000), testMarket()); !d.Allowed {
		t.Fatalf("expected allowed, got %+v", d)
	}
	// 0.2 * 65000 / 10 = 1300 > 1000
	assertRejected(t, e.CheckOrder(limitBuy(0.2, 65_000), testMarket()), CodeMarginInsufficient)
}

func TestDailyLossLimit(t *testing.T) {
	e := NewEngine(testLimits())
	e.RegisterAccount(testAcct, Account{Equity: 10_000, DailyPnL: -199})
	if d := e.CheckOrder(limitBuy(1, 65_000), testMarket()); !d.Allowed {
		t.Fatalf("expected allowed, got %+v", d)
	}
	e.RegisterAccount(testAcct, Account{Equity: 10_000, DailyPnL: -200})
	assertRejected(t, e.CheckOrder(limitBuy(1, 65_000), testMarket()), CodeDailyLossLimit)
}

func TestRateLimit(t *testing.T) {
	limits := testLimits()
	limits.MaxOrdersPerSecond = 1
	limits.RateLimitBurst = 2
	e := NewEngine(limits)
	e.RegisterAccount(testAcct, Account{Equity: 1_000_000})

	now := time.Unix(0, 0)
	e.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if d := e.CheckOrder(limitBuy(1, 65_000), testMarket()); !d.Allowed {
			t.Fatalf("request %d should be allowed, got %+v", i, d)
		}
	}
	assertRejected(t, e.CheckOrder(limitBuy(1, 65_000), testMarket()), CodeRateLimited)

	now = now.Add(time.Second)
	if d := e.CheckOrder(limitBuy(1, 65_000), testMarket()); !d.Allowed {
		t.Fatalf("request after refill should be allowed, got %+v", d)
	}
}

func TestRecordFill(t *testing.T) {
	e := newTestEngine(1_000_000)
	e.RecordFill(testAcct, testSymbol, SideBuy, 1, 100)
	e.RecordFill(testAcct, testSymbol, SideBuy, 1, 200)
	if q := e.PositionQty(testAcct, testSymbol); q != 2 {
		t.Fatalf("expected qty 2, got %v", q)
	}
	acct := e.accounts[testAcct]
	if avg := acct.Positions[testSymbol].AvgPrice; avg != 150 {
		t.Fatalf("expected avg 150, got %v", avg)
	}

	// 减仓不改均价。
	e.RecordFill(testAcct, testSymbol, SideSell, 1, 300)
	if avg := acct.Positions[testSymbol].AvgPrice; avg != 150 {
		t.Fatalf("expected avg 150 after reduce, got %v", avg)
	}

	// 反手重置均价。
	e.RecordFill(testAcct, testSymbol, SideSell, 2, 250)
	if q := e.PositionQty(testAcct, testSymbol); q != -1 {
		t.Fatalf("expected qty -1 after flip, got %v", q)
	}
	if avg := acct.Positions[testSymbol].AvgPrice; avg != 250 {
		t.Fatalf("expected avg 250 after flip, got %v", avg)
	}
}

func TestMarketOrderUsesBestPrice(t *testing.T) {
	e := NewEngine(Limits{MaxOrderNotional: 65_005})
	e.RegisterAccount(testAcct, Account{Equity: 1_000_000})
	req := OrderRequest{
		AccountID: testAcct, Symbol: testSymbol, Side: SideBuy,
		OrderType: OrderTypeMarket, Qty: 1,
	}
	// 买一价 65010 * 1 > 65005，应被名义金额限制拒绝。
	assertRejected(t, e.CheckOrder(req, testMarket()), CodeOrderNotionalLimit)
}
