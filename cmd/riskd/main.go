package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"sync"

	"github.com/quantalpha2024/bybit-risk-control/internal/risk"
	rulefilter "github.com/quantalpha2024/bybit-risk-control/internal/rules"
)

type server struct {
	engine  *risk.Engine
	mu      sync.RWMutex
	markets map[string]risk.Market
}

func newServer() *server {
	e := risk.NewEngine(risk.Limits{
		MaxOrderQty:        100,
		MaxOrderNotional:   5_000_000,
		PriceBandPct:       0.05,
		MaxPositionQty:     map[string]float64{"BTCUSDT": 50, "ETHUSDT": 500},
		MaxLeverage:        10,
		MaxDailyLossPct:    0.02,
		MaxOrdersPerSecond: 20,
		RateLimitBurst:     20,
	})
	e.RegisterAccount("demo", risk.Account{Equity: 100_000})

	return &server{
		engine: e,
		markets: map[string]risk.Market{
			"BTCUSDT": {Symbol: "BTCUSDT", MarkPrice: 65_000, BestBid: 64_990, BestAsk: 65_010},
			"ETHUSDT": {Symbol: "ETHUSDT", MarkPrice: 3_200, BestBid: 3_199, BestAsk: 3_201},
		},
	}
}

type checkRequest struct {
	risk.OrderRequest
}

type fillRequest struct {
	AccountID string    `json:"account_id"`
	Symbol    string    `json:"symbol"`
	Side      risk.Side `json:"side"`
	Qty       float64   `json:"qty"`
	Price     float64   `json:"price"`
}

func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/orders/check", s.handleCheck)
	mux.HandleFunc("POST /api/v1/fills", s.handleFill)
	mux.HandleFunc("POST /api/v1/kill-switch", s.handleKillSwitch)
	mux.HandleFunc("POST /api/v1/markets", s.handleMarket)
	mux.HandleFunc("POST /api/v1/orders/evaluate", s.handleEvaluate)
	return mux
}

func (s *server) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	var in rulefilter.Input
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	writeJSON(w, http.StatusOK, rulefilter.Evaluate(in))
}

func (s *server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var req checkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	s.mu.RLock()
	market, ok := s.markets[req.Symbol]
	s.mu.RUnlock()
	if !ok {
		writeJSON(w, http.StatusBadRequest, risk.Decision{
			Allowed: false, Code: risk.CodeInvalidOrder, Reason: "unknown symbol",
		})
		return
	}
	writeJSON(w, http.StatusOK, s.engine.CheckOrder(req.OrderRequest, market))
}

func (s *server) handleFill(w http.ResponseWriter, r *http.Request) {
	var req fillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	s.engine.RecordFill(req.AccountID, req.Symbol, req.Side, req.Qty, req.Price)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"position": s.engine.PositionQty(req.AccountID, req.Symbol),
	})
}

func (s *server) handleKillSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccountID string `json:"account_id"`
		On        bool   `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	s.engine.SetKillSwitch(req.AccountID, req.On)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "account_id": req.AccountID, "on": req.On})
}

func (s *server) handleMarket(w http.ResponseWriter, r *http.Request) {
	var m risk.Market
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil || m.Symbol == "" || m.MarkPrice <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid market"})
		return
	}
	s.mu.Lock()
	if m.BestBid <= 0 {
		m.BestBid = m.MarkPrice
	}
	if m.BestAsk <= 0 {
		m.BestAsk = m.MarkPrice
	}
	s.markets[m.Symbol] = m
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, m)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	log.Printf("riskd listening on %s", *addr)
	if err := http.ListenAndServe(*addr, newServer().routes()); err != nil {
		log.Fatal(err)
	}
}
