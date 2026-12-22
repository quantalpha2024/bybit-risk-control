package rules

import (
	"bytes"
	"encoding/json"
)

// Source 字段生效值命中的配置层级。
type Source string

const (
	SourceUserSymbol Source = "USER_SYMBOL"
	SourceUser       Source = "USER"
	SourceSymbol     Source = "SYMBOL"
	SourceGlobal     Source = "GLOBAL"
	SourceDefault    Source = "DEFAULT"
)

// 拒绝原因。
const (
	ReasonTradingDisabled        = "TRADING_DISABLED"
	ReasonMarketOrderDisabled    = "MARKET_ORDER_DISABLED"
	ReasonMaxOrderNotionalExceed = "MAX_ORDER_NOTIONAL_EXCEEDED"
)

const (
	StatusAccepted = "ACCEPTED"
	StatusRejected = "REJECTED"
)

// Decimal 兼容 JSON 字符串或数字，保留原始文本用于输出和精确比较。
type Decimal string

func (d *Decimal) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		*d = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*d = Decimal(s)
		return nil
	}
	*d = Decimal(string(b))
	return nil
}

// LayerConfig 单层规则配置；nil 表示该字段未配置。
type LayerConfig struct {
	MaxOrderNotional *Decimal `json:"maxOrderNotional"`
	AllowMarket      *bool    `json:"allowMarket"`
	AllowTrading     *bool    `json:"allowTrading"`
}

// Input 规则配置 + 待校验订单列表。
type Input struct {
	UserSymbols map[string]map[string]LayerConfig `json:"userSymbols"`
	Users       map[string]LayerConfig            `json:"users"`
	Symbols     map[string]LayerConfig            `json:"symbols"`
	Global      LayerConfig                       `json:"global"`
	Orders      []Order                           `json:"orders"`
}

// Order 待校验订单。
type Order struct {
	OrderID        string  `json:"orderId"`
	UserID         string  `json:"userId"`
	Symbol         string  `json:"symbol"`
	Type           string  `json:"type"` // MARKET / LIMIT
	Price          Decimal `json:"price"`
	EstimatedPrice Decimal `json:"estimatedPrice"`
	Quantity       Decimal `json:"quantity"`
}

// Rule 生效规则值及其来源。
type Rule[T any] struct {
	Value  T      `json:"value"`
	Source Source `json:"source"`
}

// EffectiveRules 单笔订单的生效规则。
type EffectiveRules struct {
	MaxOrderNotional *Rule[string] `json:"maxOrderNotional,omitempty"`
	AllowMarket      Rule[bool]    `json:"allowMarket"`
	AllowTrading     Rule[bool]    `json:"allowTrading"`
}

// OrderResult 单笔订单校验结果。
type OrderResult struct {
	OrderID        string         `json:"orderId"`
	Status         string         `json:"status"`
	Reasons        []string       `json:"reasons"`
	EffectiveRules EffectiveRules `json:"effectiveRules"`
}

// Output 批量校验结果。
type Output struct {
	Orders []OrderResult `json:"orders"`
}
