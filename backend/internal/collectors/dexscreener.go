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
	pairs       map[string][]models.DexPair // candidates per base symbol (main contract only)
	fetchedAt   map[string]time.Time
	ttl         time.Duration
	minLiq      float64
	minVolH24   float64
	tokenBucket chan struct{}
}

func NewDexCache(cacheSeconds int, minLiquidity, minVolumeH24 float64) *DexCache {
	d := &DexCache{
		pairs:       make(map[string][]models.DexPair),
		fetchedAt:   make(map[string]time.Time),
		ttl:         time.Duration(cacheSeconds) * time.Second,
		minLiq:      minLiquidity,
		minVolH24:   minVolumeH24,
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
	return d.BestFor(symbol, 0, nil)
}

// BestFor picks the candidate closest to refPrice (if >0), otherwise highest organic volume.
// When preferChains is non-empty (BingX deposit networks mapped to DexScreener), only those
// chains are considered — so CRO/ERC20 never matches a Solana wash farm.
func (d *DexCache) BestFor(symbol string, refPrice float64, preferChains []string) (models.DexPair, bool) {
	base := BaseSymbol(symbol)
	d.mu.RLock()
	defer d.mu.RUnlock()
	cands := d.pairs[base]
	if len(cands) == 0 {
		return models.DexPair{}, false
	}
	prefer := make(map[string]struct{}, len(preferChains))
	for _, c := range preferChains {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" {
			prefer[c] = struct{}{}
		}
	}
	restrict := len(prefer) > 0

	best := models.DexPair{}
	bestScore := -1.0
	for _, p := range cands {
		if restrict {
			if _, ok := prefer[strings.ToLower(p.ChainID)]; !ok {
				continue
			}
		}
		vol := organicVolumeScore(p.VolumeM5, p.VolumeH1, p.VolumeH24)
		if vol <= 0 {
			vol = p.VolumeH24
		}
		if refPrice > 0 {
			diff := absRatio(p.PriceUSD, refPrice)
			// reject obvious ticker collisions (>60% price gap)
			if diff > 0.60 {
				continue
			}
			score := (vol*3 + p.Liquidity) / (1 + diff*10)
			if score > bestScore {
				bestScore = score
				best = p
			}
			continue
		}
		score := vol*3 + p.Liquidity
		if score > bestScore {
			bestScore = score
			best = p
		}
	}
	if bestScore < 0 {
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

	// Query by ticker only — "BASE/USDT" makes DexScreener return unrelated junk.
	q := url.Values{}
	q.Set("q", base)
	var resp struct {
		Pairs []struct {
			ChainID     string `json:"chainId"`
			DexID       string `json:"dexId"`
			URL         string `json:"url"`
			PairAddress string `json:"pairAddress"`
			BaseToken   struct {
				Address string `json:"address"`
				Symbol  string `json:"symbol"`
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

	type rawCand struct {
		pair models.DexPair
		key  string // chain:tokenAddress — identifies the contract
	}
	raw := make([]rawCand, 0, len(resp.Pairs))
	volByContract := make(map[string]float64)

	for _, p := range resp.Pairs {
		if !quoteIsStable(p.QuoteToken.Symbol) {
			continue
		}
		if !strings.EqualFold(p.BaseToken.Symbol, base) {
			continue
		}
		price := parseFloat(p.PriceUsd)
		if price <= 0 {
			continue
		}
		tokenAddr := strings.ToLower(strings.TrimSpace(p.BaseToken.Address))
		if tokenAddr == "" || p.PairAddress == "" {
			continue
		}
		if isFakeLiquidity(p.Liquidity.USD, p.Volume.M5, p.Volume.H1, p.Volume.H24) {
			continue
		}
		cand := models.DexPair{
			Symbol:       base,
			PriceUSD:     price,
			Liquidity:    p.Liquidity.USD,
			VolumeM5:     p.Volume.M5,
			VolumeH1:     p.Volume.H1,
			VolumeH24:    p.Volume.H24,
			ChainID:      p.ChainID,
			DexID:        p.DexID,
			PairURL:      p.URL,
			PairAddr:     p.PairAddress,
			TokenAddress: tokenAddr,
			UpdatedAt:    time.Now().UTC(),
		}
		key := strings.ToLower(p.ChainID) + ":" + tokenAddr
		raw = append(raw, rawCand{pair: cand, key: key})
		volByContract[key] += organicVolumeScore(p.Volume.M5, p.Volume.H1, p.Volume.H24)
	}

	if len(raw) == 0 {
		d.mu.Lock()
		d.fetchedAt[base] = time.Now().UTC()
		d.pairs[base] = nil
		d.mu.Unlock()
		return nil
	}

	// Main contract per chain (not globally) — Solana wash farms must not beat ERC20 CRO/ICP.
	mainByChain := make(map[string]string)
	mainVolByChain := make(map[string]float64)
	for k, v := range volByContract {
		chain, _, _ := strings.Cut(k, ":")
		if v > mainVolByChain[chain] {
			mainVolByChain[chain] = v
			mainByChain[chain] = k
		}
	}
	allowed := make(map[string]struct{}, len(mainByChain))
	for _, k := range mainByChain {
		allowed[k] = struct{}{}
	}

	cands := make([]models.DexPair, 0, 16)
	for _, r := range raw {
		if _, ok := allowed[r.key]; !ok {
			continue
		}
		if r.pair.Liquidity < d.minLiq {
			continue
		}
		if d.minVolH24 > 0 && r.pair.VolumeH24 < d.minVolH24 {
			continue
		}
		cands = append(cands, r.pair)
	}

	// If volume filter wiped everything, keep liquid main-contract pairs anyway.
	if len(cands) == 0 {
		for _, r := range raw {
			if _, ok := allowed[r.key]; !ok {
				continue
			}
			if r.pair.Liquidity < d.minLiq {
				continue
			}
			cands = append(cands, r.pair)
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		si := organicVolumeScore(cands[i].VolumeM5, cands[i].VolumeH1, cands[i].VolumeH24)
		sj := organicVolumeScore(cands[j].VolumeM5, cands[j].VolumeH1, cands[j].VolumeH24)
		if si == sj {
			return cands[i].Liquidity > cands[j].Liquidity
		}
		return si > sj
	})
	if len(cands) > 24 {
		cands = cands[:24]
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.fetchedAt[base] = time.Now().UTC()
	d.pairs[base] = cands
	return nil
}

func quoteIsStable(sym string) bool {
	switch strings.ToUpper(strings.TrimSpace(sym)) {
	case "USDT", "USDC", "USD", "DAI", "BUSD", "FDUSD", "USDT0", "USDC.E":
		return true
	default:
		return false
	}
}

// isFakeLiquidity rejects honeypot/scam pools with huge locked liq and near-zero / wash volume.
func isFakeLiquidity(liq, volM5, volH1, volH24 float64) bool {
	if liq <= 0 {
		return true
	}
	if liq >= 100_000 && volH24 < 1_000 {
		return true
	}
	if liq >= 50_000 && volH24/liq < 0.001 {
		return true
	}
	// Giant "liquidity" with no fresh flow but inflated H24 — typical wash farm mirrors.
	if liq >= 1_000_000 && volM5 < 1 && volH1 > 5_000 && volH24 >= 50_000 {
		return true
	}
	return false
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
