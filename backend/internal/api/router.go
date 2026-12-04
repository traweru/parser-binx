package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/gorilla/websocket"
	"github.com/traweru/parser-binx/internal/collectors"
	"github.com/traweru/parser-binx/internal/config"
	"github.com/traweru/parser-binx/internal/engine"
	"github.com/traweru/parser-binx/internal/models"
	"github.com/traweru/parser-binx/internal/store"
)

type Server struct {
	cfg    config.Config
	store  *store.Store
	hub    *Hub
	wallets *store.WalletDB
	whales *engine.WhaleScanner
}

func NewServer(cfg config.Config, st *store.Store, hub *Hub, wallets *store.WalletDB, whales *engine.WhaleScanner) *Server {
	return &Server{cfg: cfg, store: st, hub: hub, wallets: wallets, whales: whales}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*", "http://localhost:3000", "http://127.0.0.1:3000", "http://localhost:3001"},
		AllowedMethods:   []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: false,
		MaxAge:           300,
	}))

	r.Get("/api/health", s.handleHealth)
	r.Get("/api/spreads/live", s.handleLive)
	r.Get("/api/spreads/history", s.handleHistory)
	r.Get("/api/calls", s.handleCalls)
	r.Get("/api/channels", s.handleChannels)
	r.Get("/api/whales", s.handleWhales)
	r.Get("/api/wallets", s.handleWallets)
	r.Post("/api/wallets/tag", s.handleWalletTag)
	r.Post("/api/whales/scan", s.handleWhaleScan)
	r.Get("/ws/spreads", s.handleWS)
	return r
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	stats := ""
	if s.wallets != nil {
		stats = s.wallets.Stats()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"time":    time.Now().UTC(),
		"minPct":  s.cfg.MinSpreadPct,
		"history": s.cfg.HistoryMinutes,
		"whales":  stats,
	})
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"spreads": s.store.Live(),
		"ts":      time.Now().UTC(),
	})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	minutes := s.cfg.HistoryMinutes
	if v := r.URL.Query().Get("minutes"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			minutes = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"spreads": s.store.History(minutes),
		"minutes": minutes,
		"ts":      time.Now().UTC(),
	})
}

func (s *Server) handleCalls(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"calls": s.store.Calls(),
		"ts":    time.Now().UTC(),
	})
}

func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"channels": s.store.Channels(),
	})
}

func (s *Server) handleWhales(w http.ResponseWriter, r *http.Request) {
	events := []models.WhaleEvent{}
	if s.whales != nil {
		events = s.whales.Events()
	}
	if len(events) == 0 && s.wallets != nil {
		if dbEvents, err := s.wallets.ListEvents(30); err == nil {
			events = dbEvents
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events": events,
		"ts":     time.Now().UTC(),
	})
}

func (s *Server) handleWallets(w http.ResponseWriter, r *http.Request) {
	if s.wallets == nil {
		writeJSON(w, http.StatusOK, map[string]any{"wallets": []any{}})
		return
	}
	tag := r.URL.Query().Get("tag")
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	list, err := s.wallets.ListWallets(tag, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"wallets": list})
}

func (s *Server) handleWalletTag(w http.ResponseWriter, r *http.Request) {
	if s.wallets == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "wallet db unavailable"})
		return
	}
	var body struct {
		Address string `json:"address"`
		ChainID string `json:"chainId"`
		Tag     string `json:"tag"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad json"})
		return
	}
	tag := models.WalletTag(strings.ToLower(body.Tag))
	switch tag {
	case models.TagWhale, models.TagSniper, models.TagBot, models.TagSEO, models.TagUnknown:
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "tag must be whale|sniper|bot|seo|unknown"})
		return
	}
	if err := s.wallets.SetTag(body.ChainID, body.Address, tag, body.Note); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWhaleScan(w http.ResponseWriter, r *http.Request) {
	if s.whales == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "whale scanner unavailable"})
		return
	}
	var body struct {
		Symbol string `json:"symbol"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	sym := strings.ToUpper(strings.TrimSpace(body.Symbol))
	if sym == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "symbol required"})
		return
	}
	var target *models.Spread
	for _, sp := range s.store.Live() {
		if collectors.BaseSymbol(sp.Symbol) == collectors.BaseSymbol(sym) && sp.PairAddress != "" {
			cp := sp
			target = &cp
			break
		}
	}
	if target == nil {
		for _, sp := range s.store.History(30) {
			if collectors.BaseSymbol(sp.Symbol) == collectors.BaseSymbol(sym) && sp.PairAddress != "" {
				cp := sp
				target = &cp
				break
			}
		}
	}
	if target == nil {
		pair, err := collectors.LookupBestPair(r.Context(), sym, 0)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		target = &models.Spread{
			Symbol:      pair.Symbol + "/USDT",
			Market:      models.MarketSpot,
			DEXPrice:    pair.PriceUSD,
			DEXLiq:      pair.Liquidity,
			ChainID:     pair.ChainID,
			PairURL:     pair.PairURL,
			PairAddress: pair.PairAddr,
			DexTradeURL: pair.PairURL,
			SpreadPct:   s.cfg.WhaleSpreadPct,
		}
	}
	ev, err := s.whales.ForceScan(r.Context(), *target)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": ev})
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.hub.Add(conn)
	defer s.hub.Remove(conn)

	_ = conn.WriteJSON(map[string]any{
		"type":    "spreads",
		"payload": s.store.Live(),
	})

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
