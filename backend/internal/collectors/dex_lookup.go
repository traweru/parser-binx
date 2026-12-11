package collectors

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

// LookupBestPair searches DexScreener for the main-contract stable pair of a symbol.
func LookupBestPair(ctx context.Context, symbol string, minLiq float64) (models.DexPair, error) {
	return LookupBestPairOnChains(ctx, symbol, minLiq, nil)
}

// LookupBestPairOnChains prefers DexScreener chains mapped from BingX deposit networks.
func LookupBestPairOnChains(ctx context.Context, symbol string, minLiq float64, preferChains []string) (models.DexPair, error) {
	base := strings.ToUpper(BaseSymbol(symbol))
	if base == "" {
		return models.DexPair{}, fmt.Errorf("empty symbol")
	}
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
	if err := fetchJSON(ctx, dexSearchURL+"?"+q.Encode(), &resp); err != nil {
		return models.DexPair{}, err
	}

	prefer := make(map[string]struct{}, len(preferChains))
	for _, c := range preferChains {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" {
			prefer[c] = struct{}{}
		}
	}
	restrict := len(prefer) > 0

	type row struct {
		pair models.DexPair
		key  string
	}
	rows := make([]row, 0, len(resp.Pairs))
	volBy := make(map[string]float64)
	for _, p := range resp.Pairs {
		if !quoteIsStable(p.QuoteToken.Symbol) {
			continue
		}
		if !strings.EqualFold(p.BaseToken.Symbol, base) {
			continue
		}
		if restrict {
			if _, ok := prefer[strings.ToLower(p.ChainID)]; !ok {
				continue
			}
		}
		price := parseFloat(p.PriceUsd)
		tokenAddr := strings.ToLower(strings.TrimSpace(p.BaseToken.Address))
		if price <= 0 || tokenAddr == "" || p.PairAddress == "" {
			continue
		}
		if isFakeLiquidity(p.Liquidity.USD, p.Volume.M5, p.Volume.H1, p.Volume.H24) {
			continue
		}
		key := strings.ToLower(p.ChainID) + ":" + tokenAddr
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
		rows = append(rows, row{pair: cand, key: key})
		volBy[key] += organicVolumeScore(p.Volume.M5, p.Volume.H1, p.Volume.H24)
	}
	if len(rows) == 0 {
		return models.DexPair{}, fmt.Errorf("no DEX pair for %s", base)
	}

	mainByChain := make(map[string]string)
	mainVolByChain := make(map[string]float64)
	for k, v := range volBy {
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

	var best models.DexPair
	found := false
	bestScore := -1.0
	for _, r := range rows {
		if _, ok := allowed[r.key]; !ok {
			continue
		}
		if minLiq > 0 && r.pair.Liquidity < minLiq {
			continue
		}
		score := organicVolumeScore(r.pair.VolumeM5, r.pair.VolumeH1, r.pair.VolumeH24)
		if !found || score > bestScore || (score == bestScore && r.pair.Liquidity > best.Liquidity) {
			best = r.pair
			bestScore = score
			found = true
		}
	}
	if !found {
		return models.DexPair{}, fmt.Errorf("no DEX pair for %s on main contract", base)
	}
	return best, nil
}
