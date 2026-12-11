package collectors

import (
	"context"
	"log"
	"math"
	"strings"
	"sync"
	"time"
)

// PoolFlowReport summarizes recent trades for wash/scam detection.
type PoolFlowReport struct {
	TradeCount     int
	UniqueWallets  int
	TopWalletShare float64 // 0..1 by trade count
	TopVolShare    float64 // 0..1 by USD volume
	WashScore      float64 // 0..1 higher = more wash-like
	Suspicious     bool
	Reason         string
	CheckedAt      time.Time
}

type walletAgg struct {
	trades int
	buy    float64
	sell   float64
}

// AnalyzePoolFlow loads recent pool trades and flags wash-trading / 1-wallet volume farms.
func AnalyzePoolFlow(ctx context.Context, chainID, pairAddress string) (PoolFlowReport, error) {
	trades, err := FetchPoolTrades(ctx, chainID, pairAddress, 0)
	if err != nil {
		return PoolFlowReport{}, err
	}
	rep := PoolFlowReport{TradeCount: len(trades), CheckedAt: time.Now().UTC()}
	if len(trades) == 0 {
		rep.Suspicious = true
		rep.Reason = "no_recent_trades"
		rep.WashScore = 1
		return rep, nil
	}

	by := make(map[string]*walletAgg, 32)
	totalVol := 0.0
	for _, t := range trades {
		w := strings.ToLower(strings.TrimSpace(t.Wallet))
		if w == "" {
			continue
		}
		a, ok := by[w]
		if !ok {
			a = &walletAgg{}
			by[w] = a
		}
		a.trades++
		totalVol += t.VolumeUSD
		if t.Kind == "buy" {
			a.buy += t.VolumeUSD
		} else {
			a.sell += t.VolumeUSD
		}
	}
	rep.UniqueWallets = len(by)
	if rep.UniqueWallets == 0 {
		rep.Suspicious = true
		rep.Reason = "no_wallets"
		rep.WashScore = 1
		return rep, nil
	}

	topTrades := 0
	topVol := 0.0
	bestWash := 0.0
	for _, a := range by {
		if a.trades > topTrades {
			topTrades = a.trades
		}
		vol := a.buy + a.sell
		if vol > topVol {
			topVol = vol
		}
		// Same wallet buys≈sells → wash / volume farming.
		mx := math.Max(a.buy, a.sell)
		mn := math.Min(a.buy, a.sell)
		if mx >= 50 && mn/mx >= 0.70 && a.trades >= 4 {
			score := mn / mx
			if score > bestWash {
				bestWash = score
			}
		}
	}
	rep.TopWalletShare = float64(topTrades) / float64(rep.TradeCount)
	if totalVol > 0 {
		rep.TopVolShare = topVol / totalVol
	}
	rep.WashScore = bestWash
	if rep.TopWalletShare > rep.WashScore {
		rep.WashScore = rep.TopWalletShare
	}
	if rep.TopVolShare > rep.WashScore {
		rep.WashScore = rep.TopVolShare
	}

	switch {
	case rep.TradeCount >= 8 && rep.UniqueWallets <= 2:
		rep.Suspicious = true
		rep.Reason = "few_wallets"
	case rep.TradeCount >= 10 && rep.UniqueWallets <= 3 && rep.TopWalletShare >= 0.50:
		rep.Suspicious = true
		rep.Reason = "wallet_concentration"
	case rep.TopVolShare >= 0.70 && rep.TradeCount >= 8:
		rep.Suspicious = true
		rep.Reason = "volume_concentration"
	case bestWash >= 0.70 && rep.TopVolShare >= 0.45:
		rep.Suspicious = true
		rep.Reason = "wash_trading"
	case rep.UniqueWallets <= 2 && rep.TradeCount >= 5:
		rep.Suspicious = true
		rep.Reason = "one_two_wallets"
	}
	return rep, nil
}

// PoolQualityCache memoizes wash checks to respect Gecko rate limits.
type PoolQualityCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]PoolFlowReport
	inflight map[string]chan struct{}
	sem     chan struct{}
}

func NewPoolQualityCache(ttl time.Duration) *PoolQualityCache {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	return &PoolQualityCache{
		ttl:      ttl,
		entries:  make(map[string]PoolFlowReport),
		inflight: make(map[string]chan struct{}),
		sem:      make(chan struct{}, 2),
	}
}

func poolKey(chainID, pair string) string {
	return strings.ToLower(strings.TrimSpace(chainID)) + ":" + strings.ToLower(strings.TrimSpace(pair))
}

// Allow returns false when the pool looks like wash/scam volume farming.
// On API errors / unsupported chain it fails open (allow) so monitoring stays up.
func (c *PoolQualityCache) Allow(ctx context.Context, chainID, pairAddress string) bool {
	if c == nil || pairAddress == "" || chainID == "" {
		return true
	}
	if _, ok := GeckoNetwork(chainID); !ok {
		return true
	}
	key := poolKey(chainID, pairAddress)
	c.mu.Lock()
	if rep, ok := c.entries[key]; ok && time.Since(rep.CheckedAt) < c.ttl {
		c.mu.Unlock()
		return !rep.Suspicious
	}
	wait, exists := c.inflight[key]
	if !exists {
		wait = make(chan struct{})
		c.inflight[key] = wait
		c.mu.Unlock()
		go c.refresh(key, chainID, pairAddress, wait)
	} else {
		c.mu.Unlock()
	}

	select {
	case <-ctx.Done():
		return true
	case <-wait:
	case <-time.After(3 * time.Second):
		// Don't block spread engine; allow until result is cached.
		return true
	}

	c.mu.Lock()
	rep, ok := c.entries[key]
	c.mu.Unlock()
	if !ok {
		return true
	}
	return !rep.Suspicious
}

func (c *PoolQualityCache) refresh(key, chainID, pairAddress string, done chan struct{}) {
	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(done)
	}()

	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-time.After(2 * time.Second):
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	rep, err := AnalyzePoolFlow(ctx, chainID, pairAddress)
	if err != nil {
		log.Printf("pool quality %s %s: %v", chainID, pairAddress, err)
		rep = PoolFlowReport{CheckedAt: time.Now().UTC(), Suspicious: false, Reason: "check_error"}
	} else if rep.Suspicious {
		log.Printf("pool quality REJECT %s %s trades=%d wallets=%d topShare=%.2f wash=%.2f reason=%s",
			chainID, pairAddress, rep.TradeCount, rep.UniqueWallets, rep.TopWalletShare, rep.WashScore, rep.Reason)
	}
	c.mu.Lock()
	c.entries[key] = rep
	c.mu.Unlock()
}
