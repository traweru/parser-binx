package collectors

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

const dexSearchURL = "https://api.dexscreener.com/latest/dex/search"

type DexCache struct {
	mu          sync.RWMutex
	pairs       map[string][]models.DexPair // candidates per base symbol
	fetchedAt   map[string]time.Time
	ttl         time.Duration
	minLiq      float64
	tokenBucket chan struct{}
}

func NewDexCache(cacheSeconds int, minLiquidity float64) *DexCache {
	d := &DexCache{
		pairs:       make(map[string][]models.DexPair),
		fetchedAt:   make(map[string]time.Time),
		ttl:         time.Duration(cacheSeconds) * time.Second,
		minLiq:      minLiquidity,
		tokenBucket: make(chan struct{}, 5),
	}
	// ~4.5 req/s ≈ 270/min under DexScreener 300/min limit
	go func() {
		t := time.NewTicker(220 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			select {
			case d.tokenBucket <- struct{}{}:
			default:
			}
		}
	}()
	return d
}

func (d *DexCache) Get(symbol string) (models.DexPair, bool) {
	return d.BestFor(symbol, 0)
}

// BestFor picks the candidate closest to refPrice (if >0), otherwise highest liquidity.
func (d *DexCache) BestFor(symbol string, refPrice float64) (models.DexPair, bool) {
	base := BaseSymbol(symbol)
	d.mu.RLock()
	defer d.mu.RUnlock()
	cands := d.pairs[base]
	if len(cands) == 0 {
		return models.DexPair{}, false
	}
	best := cands[0]
	bestScore := -1.0
	for _, p := range cands {
		if refPrice > 0 {
			diff := absRatio(p.PriceUSD, refPrice)
			// reject obvious ticker collisions (>60% price gap)
			if diff > 0.60 {
				continue
			}
			score := p.Liquidity / (1 + diff*10)
			if score > bestScore {
				bestScore = score
				best = p
			}
			continue
		}
		if p.Liquidity > best.Liquidity {
			best = p
		}
	}
	if refPrice > 0 && bestScore < 0 {
		return models.DexPair{}, false
	}
	return best, true
}

func absRatio(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return 1
	}
	if a > b {
		return (a - b) / b
	}
	return (b - a) / a
}

func (d *DexCache) Warm(ctx context.Context, symbols []string) {
	uniq := make(map[string]struct{})
	for _, s := range symbols {
		uniq[BaseSymbol(s)] = struct{}{}
	}
	bases := make([]string, 0, len(uniq))
	for b := range uniq {
		bases = append(bases, b)
	}
	sort.Strings(bases)

	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for _, base := range bases {
		if d.fresh(base) {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(base string) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := d.fetchOne(ctx, base); err != nil {
				log.Printf("dexscreener %s: %v", base, err)
			}
		}(base)
	}
	wg.Wait()
}

func (d *DexCache) fresh(base string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	t, ok := d.fetchedAt[base]
	return ok && time.Since(t) < d.ttl
}

func (d *DexCache) fetchOne(ctx context.Context, base string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-d.tokenBucket:
	}

	q := url.Values{}
	q.Set("q", base+"/USDT")
	var resp struct {
		Pairs []struct {
			ChainID     string `json:"chainId"`
			DexID       string `json:"dexId"`
			URL         string `json:"url"`
			PairAddress string `json:"pairAddress"`
			BaseToken   struct {
				Symbol string `json:"symbol"`
			} `json:"baseToken"`
			QuoteToken struct {
				Symbol string `json:"symbol"`
			} `json:"quoteToken"`
			PriceUsd  string `json:"priceUsd"`
			Liquidity struct {
				USD float64 `json:"usd"`
			} `json:"liquidity"`
			Volume struct {
				M5  float64 `json:"m5"`
				H1  float64 `json:"h1"`
				H24 float64 `json:"h24"`
			} `json:"volume"`
		} `json:"pairs"`
	}
	endpoint := dexSearchURL + "?" + q.Encode()
	if err := fetchJSON(ctx, endpoint, &resp); err != nil {
		return err
	}

	cands := make([]models.DexPair, 0, 8)
	for _, p := range resp.Pairs {
		if !quoteIsStable(p.QuoteToken.Symbol) {
			continue
		}
		if !strings.EqualFold(p.BaseToken.Symbol, base) {
			continue
		}
		price := parseFloat(p.PriceUsd)
		if price <= 0 || p.Liquidity.USD < d.minLiq {
			continue
		}
		cands = append(cands, models.DexPair{
			Symbol:    base,
			PriceUSD:  price,
			Liquidity: p.Liquidity.USD,
			VolumeM5:  p.Volume.M5,
			VolumeH1:  p.Volume.H1,
			VolumeH24: p.Volume.H24,
			ChainID:   p.ChainID,
			DexID:     p.DexID,
			PairURL:   p.URL,
			PairAddr:  p.PairAddress,
			UpdatedAt: time.Now().UTC(),
		})
	}
	sort.Slice(cands, func(i, j int) bool {
		return cands[i].Liquidity > cands[j].Liquidity
	})
	if len(cands) > 12 {
		cands = cands[:12]
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.fetchedAt[base] = time.Now().UTC()
	d.pairs[base] = cands
	return nil
}

func quoteIsStable(sym string) bool {
	switch strings.ToUpper(sym) {
	case "USDT", "USDC", "USD", "DAI", "BUSD", "FDUSD":
		return true
	default:
		return false
	}
}

func (d *DexCache) Stats() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	n := 0
	for _, c := range d.pairs {
		n += len(c)
	}
	return fmt.Sprintf("symbols=%d candidates=%d", len(d.pairs), n)
}
