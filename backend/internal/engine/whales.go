package engine

import (
	"context"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/collectors"
	"github.com/traweru/parser-binx/internal/config"
	"github.com/traweru/parser-binx/internal/models"
	"github.com/traweru/parser-binx/internal/store"
)

type WhaleScanner struct {
	cfg      config.Config
	wallets  *store.WalletDB
	mu       sync.RWMutex
	events   []models.WhaleEvent
	lastScan map[string]time.Time
	sem      chan struct{}
}

func NewWhaleScanner(cfg config.Config, wallets *store.WalletDB) *WhaleScanner {
	return &WhaleScanner{
		cfg:      cfg,
		wallets:  wallets,
		events:   make([]models.WhaleEvent, 0, 64),
		lastScan: make(map[string]time.Time),
		sem:      make(chan struct{}, 2), // max 2 parallel gecko requests
	}
}

func (w *WhaleScanner) Events() []models.WhaleEvent {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]models.WhaleEvent, len(w.events))
	copy(out, w.events)
	return out
}

func (w *WhaleScanner) cooldown() time.Duration {
	return 2 * time.Minute
}

func (w *WhaleScanner) lookback() time.Duration {
	min := w.cfg.WhaleLookbackMin
	if min <= 0 {
		min = 10
	}
	return time.Duration(min) * time.Minute
}

func (w *WhaleScanner) OnSpreads(ctx context.Context, spreads []models.Spread) {
	minPct := w.cfg.WhaleSpreadPct
	if minPct <= 0 {
		minPct = 5
	}
	// scan only strongest few pairs per tick
	candidates := make([]models.Spread, 0, 8)
	for _, s := range spreads {
		if s.SpreadPct < minPct || s.PairAddress == "" || s.ChainID == "" {
			continue
		}
		candidates = append(candidates, s)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].SpreadPct > candidates[j].SpreadPct
	})
	if len(candidates) > 3 {
		candidates = candidates[:3]
	}

	for _, s := range candidates {
		key := s.ChainID + ":" + s.PairAddress
		w.mu.RLock()
		last := w.lastScan[key]
		w.mu.RUnlock()
		if time.Since(last) < w.cooldown() {
			continue
		}
		w.mu.Lock()
		w.lastScan[key] = time.Now()
		w.mu.Unlock()

		go func(sp models.Spread) {
			select {
			case w.sem <- struct{}{}:
				defer func() { <-w.sem }()
			default:
				return // busy — skip this cycle
			}
			_, _ = w.scanOne(context.Background(), sp)
		}(s)
	}
}

func (w *WhaleScanner) scanOne(ctx context.Context, s models.Spread) (*models.WhaleEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	trades, err := collectors.FetchPoolTrades(ctx, s.ChainID, s.PairAddress, w.cfg.WhaleMinTradeUSD)
	if err != nil {
		log.Printf("whale scan %s %s: %v", s.Symbol, s.ChainID, err)
		return nil, err
	}
	if len(trades) == 0 {
		return nil, fmt.Errorf("no recent trades for %s on %s", s.Symbol, s.ChainID)
	}

	type agg struct {
		buy, sell float64
		txs       int
		last      time.Time
	}
	byWallet := map[string]*agg{}
	var buyVol, sellVol float64
	cut := time.Now().UTC().Add(-w.lookback())

	for _, t := range trades {
		if !t.Timestamp.IsZero() && t.Timestamp.Before(cut) {
			continue
		}
		a := byWallet[t.Wallet]
		if a == nil {
			a = &agg{}
			byWallet[t.Wallet] = a
		}
		a.txs++
		if t.Kind == "buy" {
			a.buy += t.VolumeUSD
			buyVol += t.VolumeUSD
		} else {
			a.sell += t.VolumeUSD
			sellVol += t.VolumeUSD
		}
		if t.Timestamp.After(a.last) {
			a.last = t.Timestamp
		}
	}

	flows := make([]models.WalletFlow, 0, len(byWallet))
	now := time.Now().UTC()
	for addr, a := range byWallet {
		tag := collectors.ClassifyWallet(a.txs, a.buy, a.sell)
		if w.wallets != nil {
			if existing, ok := w.wallets.GetWallet(s.ChainID, addr); ok && existing.Tag != models.TagUnknown {
				tag = existing.Tag
			}
			_ = w.wallets.UpsertWalletFlow(s.ChainID, addr, a.buy, a.sell, tag, a.last)
		}
		dom := "mixed"
		switch {
		case a.buy > a.sell*1.25:
			dom = "buy"
		case a.sell > a.buy*1.25:
			dom = "sell"
		}
		flows = append(flows, models.WalletFlow{
			Address:      addr,
			Tag:          tag,
			BuyUSD:       round2(a.buy),
			SellUSD:      round2(a.sell),
			NetUSD:       round2(a.buy - a.sell),
			TxCount:      a.txs,
			ExplorerURL:  collectors.ExplorerURL(s.ChainID, addr),
			DominantSide: dom,
		})
	}
	sort.Slice(flows, func(i, j int) bool {
		ai := flows[i].BuyUSD + flows[i].SellUSD
		aj := flows[j].BuyUSD + flows[j].SellUSD
		return ai > aj
	})
	if len(flows) > 15 {
		flows = flows[:15]
	}

	ev := models.WhaleEvent{
		ID:            fmt.Sprintf("%s-%s-%d", s.Symbol, s.PairAddress, now.Unix()),
		Symbol:        collectors.BaseSymbol(s.Symbol),
		ChainID:       s.ChainID,
		PairAddress:   s.PairAddress,
		PairURL:       s.PairURL,
		SpreadPct:     s.SpreadPct,
		Market:        s.Market,
		BuyVolumeUSD:  round2(buyVol),
		SellVolumeUSD: round2(sellVol),
		TopWallets:    flows,
		DetectedAt:    now,
	}

	if w.wallets != nil {
		_ = w.wallets.SaveEvent(ev, "")
	}

	w.mu.Lock()
	w.events = append([]models.WhaleEvent{ev}, w.events...)
	if len(w.events) > 40 {
		w.events = w.events[:40]
	}
	w.mu.Unlock()

	log.Printf("whale event %s chain=%s wallets=%d buy=%.0f sell=%.0f spread=%.2f%% lookback=%s",
		ev.Symbol, ev.ChainID, len(flows), buyVol, sellVol, s.SpreadPct, w.lookback())
	return &ev, nil
}

func (w *WhaleScanner) ForceScan(ctx context.Context, s models.Spread) (*models.WhaleEvent, error) {
	select {
	case w.sem <- struct{}{}:
		defer func() { <-w.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return w.scanOne(ctx, s)
}
