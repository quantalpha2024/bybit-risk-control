package rules

import (
	"math/big"
	"strings"
)

// Evaluate 逐笔订单按字段独立查找生效规则并校验。
func Evaluate(in Input) Output {
	out := Output{Orders: make([]OrderResult, 0, len(in.Orders))}
	for _, order := range in.Orders {
		out.Orders = append(out.Orders, EvaluateOrder(in, order))
	}
	return out
}

// EvaluateOrder 解析单笔订单的生效规则并校验拒绝原因。
func EvaluateOrder(cfg Input, order Order) OrderResult {
	eff := ResolveEffectiveRules(cfg, order)

	reasons := make([]string, 0, 3)
	if !eff.AllowTrading.Value {
		reasons = append(reasons, ReasonTradingDisabled)
	}
	if strings.EqualFold(order.Type, "MARKET") && !eff.AllowMarket.Value {
		reasons = append(reasons, ReasonMarketOrderDisabled)
	}
	if eff.MaxOrderNotional != nil && exceedsNotional(order, eff.MaxOrderNotional.Value) {
		reasons = append(reasons, ReasonMaxOrderNotionalExceed)
	}

	status := StatusAccepted
	if len(reasons) > 0 {
		status = StatusRejected
	}
	return OrderResult{
		OrderID:        order.OrderID,
		Status:         status,
		Reasons:        reasons,
		EffectiveRules: eff,
	}
}

// ResolveEffectiveRules 每个字段独立按层级查找到第一个已配置值即停止。
func ResolveEffectiveRules(cfg Input, order Order) EffectiveRules {
	var eff EffectiveRules

	if d, src, ok := resolveMaxOrderNotional(cfg, order.UserID, order.Symbol); ok {
		eff.MaxOrderNotional = &Rule[string]{Value: d, Source: src}
	}
	if v, src, ok := resolveAllowMarket(cfg, order.UserID, order.Symbol); ok {
		eff.AllowMarket = Rule[bool]{Value: v, Source: src}
	} else {
		eff.AllowMarket = Rule[bool]{Value: true, Source: SourceDefault}
	}
	if v, src, ok := resolveAllowTrading(cfg, order.UserID, order.Symbol); ok {
		eff.AllowTrading = Rule[bool]{Value: v, Source: src}
	} else {
		eff.AllowTrading = Rule[bool]{Value: true, Source: SourceDefault}
	}
	return eff
}

// orderedLayers 返回 USER_SYMBOL → USER → SYMBOL → GLOBAL 层级配置。
// includeGlobal 用于 allowTrading 排除 GLOBAL 层。
func orderedLayers(cfg Input, userID, symbol string, includeGlobal bool) []struct {
	source Source
	cfg    *LayerConfig
} {
	layers := make([]struct {
		source Source
		cfg    *LayerConfig
	}, 0, 4)

	if bySymbol, ok := cfg.UserSymbols[userID]; ok {
		if lc, ok := bySymbol[symbol]; ok {
			layers = append(layers, struct {
				source Source
				cfg    *LayerConfig
			}{SourceUserSymbol, &lc})
		}
	}
	if lc, ok := cfg.Users[userID]; ok {
		layers = append(layers, struct {
			source Source
			cfg    *LayerConfig
		}{SourceUser, &lc})
	}
	if lc, ok := cfg.Symbols[symbol]; ok {
		layers = append(layers, struct {
			source Source
			cfg    *LayerConfig
		}{SourceSymbol, &lc})
	}
	if includeGlobal {
		layers = append(layers, struct {
			source Source
			cfg    *LayerConfig
		}{SourceGlobal, &cfg.Global})
	}
	return layers
}

func resolveMaxOrderNotional(cfg Input, userID, symbol string) (string, Source, bool) {
	for _, layer := range orderedLayers(cfg, userID, symbol, true) {
		if layer.cfg.MaxOrderNotional != nil {
			return string(*layer.cfg.MaxOrderNotional), layer.source, true
		}
	}
	return "", "", false
}

func resolveAllowMarket(cfg Input, userID, symbol string) (bool, Source, bool) {
	for _, layer := range orderedLayers(cfg, userID, symbol, true) {
		if layer.cfg.AllowMarket != nil {
			return *layer.cfg.AllowMarket, layer.source, true
		}
	}
	return false, "", false
}

func resolveAllowTrading(cfg Input, userID, symbol string) (bool, Source, bool) {
	for _, layer := range orderedLayers(cfg, userID, symbol, false) {
		if layer.cfg.AllowTrading != nil {
			return *layer.cfg.AllowTrading, layer.source, true
		}
	}
	return false, "", false
}

func exceedsNotional(order Order, limit string) bool {
	limitVal, ok := parseDecimal(limit)
	if !ok {
		return false
	}
	qty, ok := parseDecimal(string(order.Quantity))
	if !ok {
		return false
	}
	priceStr := string(order.Price)
	if strings.EqualFold(order.Type, "MARKET") {
		priceStr = string(order.EstimatedPrice)
	}
	price, ok := parseDecimal(priceStr)
	if !ok {
		return false
	}
	notional := new(big.Rat).Mul(qty, price)
	return notional.Cmp(limitVal) > 0
}

func parseDecimal(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false
	}
	return r, true
}
