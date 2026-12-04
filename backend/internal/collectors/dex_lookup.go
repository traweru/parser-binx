package collectors

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

// LookupBestPair searches DexScreener for the deepest liquid stable pair of a symbol.
func LookupBestPair(ctx context.Context, symbol string, minLiq float64) (models.DexPair, error) {
	base := strings.ToUpper(BaseSymbol(symbol))
	if base == "" {
		return models.DexPair{}, fmt.Errorf("empty symbol")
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
	if err := fetchJSON(ctx, dexSearchURL+"?"+q.Encode(), &resp); err != nil {
		return models.DexPair{}, err
	}
	var best models.DexPair
	found := false
	for _, p := range resp.Pairs {
		if !quoteIsStable(p.QuoteToken.Symbol) {
			continue
		}
		if !strings.EqualFold(p.BaseToken.Symbol, base) {
			continue
		}
		price := parseFloat(p.PriceUsd)
		if price <= 0 || p.PairAddress == "" {
			continue
		}
		if minLiq > 0 && p.Liquidity.USD < minLiq {
			continue
		}
		cand := models.DexPair{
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
		}
		if !found || cand.Liquidity > best.Liquidity {
			best = cand
			found = true
		}
	}
	if !found {
		return models.DexPair{}, fmt.Errorf("no DEX pair for %s", base)
	}
	return best, nil
}
