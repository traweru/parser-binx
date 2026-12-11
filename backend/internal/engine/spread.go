package engine

import (
	"context"
	"log"
	"math"
	"sort"
	"time"

	"github.com/traweru/parser-binx/internal/collectors"
	"github.com/traweru/parser-binx/internal/config"
	"github.com/traweru/parser-binx/internal/models"
	"github.com/traweru/parser-binx/internal/store"
)

type Hub interface {
	Broadcast(spreads []models.Spread)
}

type AlertFunc func(spreads []models.Spread)

type Engine struct {
	cfg      config.Config
	settings *config.Settings
	book     *collectors.PriceBook
	dex      *collectors.DexCache
	meta     *collectors.BingXMeta
	store    *store.Store
	hub      Hub
	alert    AlertFunc
	whales   *WhaleScanner
	quality  *collectors.PoolQualityCache
}

func New(cfg config.Config, settings *config.Settings, book *collectors.PriceBook, dex *collectors.DexCache, meta *collectors.BingXMeta, st *store.Store, hub Hub, alert AlertFunc, whales *WhaleScanner, quality *collectors.PoolQualityCache) *Engine {
	return &Engine{cfg: cfg, settings: settings, book: book, dex: dex, meta: meta, store: st, hub: hub, alert: alert, whales: whales, quality: quality}
}

func (e *Engine) Run(ctx context.Context) {
	// warm dex for top volume symbols periodically
	go e.warmLoop(ctx)

	t := time.NewTicker(1 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			spreads := e.compute()
			e.store.SetLive(spreads)
			if e.hub != nil {
				e.hub.Broadcast(spreads)
			}
			if e.alert != nil && len(spreads) > 0 {
				e.alert(spreads)
			}
			if e.whales != nil && len(spreads) > 0 {
				e.whales.OnSpreads(ctx, spreads)
			}
		}
	}
}

func (e *Engine) warmLoop(ctx context.Context) {
	run := func() {
		tickers := e.book.All()
		sort.Slice(tickers, func(i, j int) bool {
			return tickers[i].Volume24h > tickers[j].Volume24h
		})
		limit := e.cfg.MaxDexSymbols
		if limit <= 0 {
			limit = 250
		}
		symbols := make([]string, 0, limit)
		seen := map[string]struct{}{}
		for _, t := range tickers {
			if len(symbols) >= limit {
				break
			}
			base := collectors.BaseSymbol(t.Symbol)
			if _, ok := seen[base]; ok {
				continue
			}
			seen[base] = struct{}{}
			symbols = append(symbols, t.Symbol)
		}
		e.dex.Warm(ctx, symbols)
		log.Printf("engine: warmed dex for %d symbols (%s)", len(symbols), e.dex.Stats())
	}
	run()
	t := time.NewTicker(45 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

func (e *Engine) compute() []models.Spread {
	now := time.Now().UTC()
	tickers := e.book.All()
	out := make([]models.Spread, 0, 64)

	for _, t := range tickers {
		if t.Last <= 0 {
			continue
		}
		if t.Volume24h > 0 && t.Volume24h < e.cfg.MinCEXVolume {
			continue
		}
		base := collectors.BaseSymbol(t.Symbol)
		var preferChains []string
		if e.meta != nil && e.meta.HasDepositData() {
			if info, ok := e.meta.Deposit(base); ok && len(info.Networks) > 0 {
				preferChains = collectors.DexChainsForBingXNetworks(info.Networks)
				// Deposit networks known but none map to a DexScreener chain → no arb path.
				if len(preferChains) == 0 {
					continue
				}
			}
		}
		dex, ok := e.dex.BestFor(t.Symbol, t.Last, preferChains)
		if !ok || dex.PriceUSD <= 0 {
			continue
		}

		spreadBuyDex := (t.Last - dex.PriceUSD) / dex.PriceUSD * 100
		spreadBuyCEX := (dex.PriceUSD - t.Last) / t.Last * 100

		var bestPct float64
		var dir models.Direction
		if math.Abs(spreadBuyDex) >= math.Abs(spreadBuyCEX) {
			bestPct = spreadBuyDex
			dir = models.BuyDexSellCEX
			if bestPct < 0 {
				bestPct = -bestPct
				dir = models.BuyCEXSellDex
			}
		} else {
			bestPct = spreadBuyCEX
			dir = models.BuyCEXSellDex
			if bestPct < 0 {
				bestPct = -bestPct
				dir = models.BuyDexSellCEX
			}
		}

		minPct := e.cfg.MinSpreadPct
		if e.settings != nil {
			minPct = e.settings.GetMinSpread()
		}
		if bestPct < minPct {
			continue
		}
		// Only spend Gecko trade-checks on pairs that already look like a spread.
		if e.quality != nil && dex.PairAddr != "" && dex.ChainID != "" {
			if !e.quality.Allow(context.Background(), dex.ChainID, dex.PairAddr) {
				continue
			}
		}

		hasCall, side := e.store.HasCall(base)
		bingxOK := true
		if e.meta != nil {
			bingxOK = e.meta.Tradable(t.Market, t.Symbol)
		}
		dexOK := dex.Liquidity >= e.cfg.MinDEXLiquidity && dex.PairURL != ""

		sp := models.Spread{
			Symbol:        t.Symbol,
			Market:        t.Market,
			CEXPrice:      t.Last,
			DEXPrice:      dex.PriceUSD,
			SpreadPct:     round2(bestPct),
			Direction:     dir,
			CEXVolume:     t.Volume24h,
			DEXLiq:        dex.Liquidity,
			DEXVolumeM5:   dex.VolumeM5,
			ChainID:       dex.ChainID,
			PairURL:       dex.PairURL,
			PairAddress:   dex.PairAddr,
			BingXTradeURL: collectors.BingXTradeURL(t.Market, t.Symbol),
			DexTradeURL:   dex.PairURL,
			BingXTradable: bingxOK,
			DexSwappable:  dexOK,
			HasCall:       hasCall,
			CallSide:      side,
			SeenAt:        now,
		}
		if e.meta != nil && e.meta.HasDepositData() {
			if info, ok := e.meta.Deposit(base); ok {
				de, we := info.DepositEnable, info.WithdrawEnable
				sp.DepositEnable = &de
				sp.WithdrawEnable = &we
				sp.DepositNetworks = info.Networks
				sp.DepositKnown = true
			} else {
				sp.DepositKnown = true
				f := false
				sp.DepositEnable = &f
				sp.WithdrawEnable = &f
			}
		}
		// Arb Ready = BingX trade + DEX swap + deposit + withdraw on a matching network.
		switch {
		case !sp.BingXTradable:
			sp.ArbBlockReason = "bingx_trade_closed"
		case !sp.DexSwappable:
			sp.ArbBlockReason = "dex_swap_unavailable"
		case !sp.DepositKnown || sp.DepositEnable == nil || sp.WithdrawEnable == nil:
			sp.ArbBlockReason = "deposit_status_unknown"
		case !*sp.DepositEnable:
			sp.ArbBlockReason = "deposit_closed"
		case !*sp.WithdrawEnable:
			sp.ArbBlockReason = "withdraw_closed"
		case len(sp.DepositNetworks) > 0 && !collectors.ChainMatchesDeposit(sp.ChainID, sp.DepositNetworks):
			sp.ArbBlockReason = "dex_wrong_network"
		default:
			sp.ArbReady = true
		}
		out = append(out, sp)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].SpreadPct > out[j].SpreadPct
	})
	return out
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
