package rules

import (
	"encoding/json"
	"reflect"
	"testing"
)

const sampleInput = `{
  "userSymbols": {
    "vip1": {"BTCUSDT": {
      "maxOrderNotional": "50000", "allowMarket": false, "allowTrading": false
    }}
  },
  "users": {
    "vip1": {"allowTrading": true},
    "blocked1": {"allowTrading": false}
  },
  "symbols": {"BTCUSDT": {"allowTrading": false}},
  "global": {"maxOrderNotional": "100000"},
  "orders": [
    {"orderId":"o1","userId":"vip1","symbol":"BTCUSDT","type":"MARKET","estimatedPrice":"30000","quantity":"2"},
    {"orderId":"o2","userId":"blocked1","symbol":"ETHUSDT","type":"LIMIT","price":"1","quantity":"1"},
    {"orderId":"o3","userId":"normal1","symbol":"BTCUSDT","type":"LIMIT","price":"1","quantity":"1"},
    {"orderId":"o4","userId":"normal1","symbol":"SOLUSDT","type":"MARKET","estimatedPrice":"1","quantity":"1"}
  ]
}`

const sampleExpected = `{
  "orders": [
    {
      "orderId":"o1", "status":"REJECTED",
      "reasons":["TRADING_DISABLED","MARKET_ORDER_DISABLED","MAX_ORDER_NOTIONAL_EXCEEDED"],
      "effectiveRules":{
        "maxOrderNotional":{"value":"50000","source":"USER_SYMBOL"},
        "allowMarket":{"value":false,"source":"USER_SYMBOL"},
        "allowTrading":{"value":false,"source":"USER_SYMBOL"}
      }
    },
    {
      "orderId":"o2", "status":"REJECTED", "reasons":["TRADING_DISABLED"],
      "effectiveRules":{
        "maxOrderNotional":{"value":"100000","source":"GLOBAL"},
        "allowMarket":{"value":true,"source":"DEFAULT"},
        "allowTrading":{"value":false,"source":"USER"}
      }
    },
    {
      "orderId":"o3", "status":"REJECTED", "reasons":["TRADING_DISABLED"],
      "effectiveRules":{
        "maxOrderNotional":{"value":"100000","source":"GLOBAL"},
        "allowMarket":{"value":true,"source":"DEFAULT"},
        "allowTrading":{"value":false,"source":"SYMBOL"}
      }
    },
    {
      "orderId":"o4", "status":"ACCEPTED", "reasons":[],
      "effectiveRules":{
        "maxOrderNotional":{"value":"100000","source":"GLOBAL"},
        "allowMarket":{"value":true,"source":"DEFAULT"},
        "allowTrading":{"value":true,"source":"DEFAULT"}
      }
    }
  ]
}`

func decodeGeneric(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return v
}

func TestSampleOutput(t *testing.T) {
	var in Input
	if err := json.Unmarshal([]byte(sampleInput), &in); err != nil {
		t.Fatalf("unmarshal input: %v", err)
	}
	got := Evaluate(in)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal output: %v", err)
	}
	if want, have := decodeGeneric(t, sampleExpected), decodeGeneric(t, string(raw)); !reflect.DeepEqual(want, have) {
		t.Fatalf("output mismatch\n got: %s\nwant: %s", raw, sampleExpected)
	}
}

func TestFieldIndependentResolution(t *testing.T) {
	in := Input{
		UserSymbols: map[string]map[string]LayerConfig{
			"u1": {"BTCUSDT": {AllowMarket: boolPtr(false)}},
		},
		Users: map[string]LayerConfig{
			"u1": {AllowTrading: boolPtr(false)},
		},
		Symbols: map[string]LayerConfig{
			"BTCUSDT": {MaxOrderNotional: decPtr("100")},
		},
		Global: LayerConfig{MaxOrderNotional: decPtr("1000"), AllowMarket: boolPtr(true)},
	}
	eff := ResolveEffectiveRules(in, Order{UserID: "u1", Symbol: "BTCUSDT", Type: "MARKET"})

	if eff.AllowMarket.Value || eff.AllowMarket.Source != SourceUserSymbol {
		t.Fatalf("allowMarket should come from USER_SYMBOL, got %+v", eff.AllowMarket)
	}
	if eff.AllowTrading.Value || eff.AllowTrading.Source != SourceUser {
		t.Fatalf("allowTrading should come from USER, got %+v", eff.AllowTrading)
	}
	if eff.MaxOrderNotional == nil || eff.MaxOrderNotional.Value != "100" || eff.MaxOrderNotional.Source != SourceSymbol {
		t.Fatalf("maxOrderNotional should come from SYMBOL, got %+v", eff.MaxOrderNotional)
	}
}

func TestAllowTradingIgnoresGlobal(t *testing.T) {
	in := Input{
		Global: LayerConfig{AllowTrading: boolPtr(false), AllowMarket: boolPtr(false)},
	}
	eff := ResolveEffectiveRules(in, Order{UserID: "u1", Symbol: "BTCUSDT"})
	if !eff.AllowTrading.Value || eff.AllowTrading.Source != SourceDefault {
		t.Fatalf("allowTrading must ignore GLOBAL, got %+v", eff.AllowTrading)
	}
	if eff.AllowMarket.Value || eff.AllowMarket.Source != SourceGlobal {
		t.Fatalf("allowMarket should honor GLOBAL, got %+v", eff.AllowMarket)
	}
}

func TestMaxOrderNotionalMissingAndLimitOnly(t *testing.T) {
	in := Input{
		Symbols: map[string]LayerConfig{
			"BTCUSDT": {AllowMarket: boolPtr(false)},
		},
		Orders: []Order{
			{OrderID: "a", UserID: "u1", Symbol: "BTCUSDT", Type: "LIMIT", Price: "100", Quantity: "1"},
			{OrderID: "b", UserID: "u1", Symbol: "BTCUSDT", Type: "MARKET", EstimatedPrice: "100", Quantity: "1"},
		},
	}
	out := Evaluate(in)
	for _, o := range out.Orders {
		if o.EffectiveRules.MaxOrderNotional != nil {
			t.Fatalf("expected nil maxOrderNotional, got %+v", o.EffectiveRules.MaxOrderNotional)
		}
	}
	if out.Orders[0].Status != StatusAccepted || len(out.Orders[0].Reasons) != 0 {
		t.Fatalf("LIMIT should not be blocked by allowMarket, got %+v", out.Orders[0])
	}
	if out.Orders[1].Status != StatusRejected || !reflect.DeepEqual(out.Orders[1].Reasons, []string{ReasonMarketOrderDisabled}) {
		t.Fatalf("MARKET should be rejected, got %+v", out.Orders[1])
	}
}

func TestNotionalBoundaryAndPrecision(t *testing.T) {
	in := Input{
		Global: LayerConfig{MaxOrderNotional: decPtr("100.00")},
		Orders: []Order{
			// 等于上限：不拒绝。
			{OrderID: "eq", UserID: "u1", Symbol: "S", Type: "LIMIT", Price: "50", Quantity: "2"},
			{OrderID: "gt", UserID: "u1", Symbol: "S", Type: "LIMIT", Price: "50.0000001", Quantity: "2"},
			{OrderID: "mkt", UserID: "u1", Symbol: "S", Type: "MARKET", EstimatedPrice: "10", Quantity: "10.01"},
		},
	}
	out := Evaluate(in)
	if out.Orders[0].Status != StatusAccepted {
		t.Fatalf("equal to limit should be accepted, got %+v", out.Orders[0])
	}
	if out.Orders[1].Status != StatusRejected || out.Orders[1].Reasons[0] != ReasonMaxOrderNotionalExceed {
		t.Fatalf("over limit should be rejected, got %+v", out.Orders[1])
	}
	if out.Orders[2].Status != StatusRejected || out.Orders[2].Reasons[0] != ReasonMaxOrderNotionalExceed {
		t.Fatalf("market over limit should be rejected, got %+v", out.Orders[2])
	}
}

func TestNumericJSONValuesAccepted(t *testing.T) {
	raw := `{"global":{"maxOrderNotional":100},"orders":[{"orderId":"o","userId":"u","symbol":"S","type":"LIMIT","price":20,"quantity":6}]}`
	var in Input
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	out := Evaluate(in)
	if out.Orders[0].Status != StatusRejected {
		t.Fatalf("expected rejected, got %+v", out.Orders[0])
	}
	if out.Orders[0].EffectiveRules.MaxOrderNotional.Value != "100" {
		t.Fatalf("expected value 100, got %+v", out.Orders[0].EffectiveRules.MaxOrderNotional)
	}
}

func boolPtr(v bool) *bool { return &v }
func decPtr(v string) *Decimal {
	d := Decimal(v)
	return &d
}
