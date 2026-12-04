package collectors

import (
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

type PriceBook struct {
	mu      sync.RWMutex
	tickers map[string]models.Ticker // key: market:symbol
}

func NewPriceBook() *PriceBook {
	return &PriceBook{tickers: make(map[string]models.Ticker)}
}

func tickerKey(market models.Market, symbol string) string {
	return string(market) + ":" + symbol
}

func (p *PriceBook) Upsert(t models.Ticker) {
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = time.Now().UTC()
	}
	p.mu.Lock()
	p.tickers[tickerKey(t.Market, t.Symbol)] = t
	p.mu.Unlock()
}

func (p *PriceBook) All() []models.Ticker {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]models.Ticker, 0, len(p.tickers))
	for _, t := range p.tickers {
		out = append(out, t)
	}
	return out
}

func (p *PriceBook) ByMarket(market models.Market) []models.Ticker {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]models.Ticker, 0)
	for _, t := range p.tickers {
		if t.Market == market {
			out = append(out, t)
		}
	}
	return out
}

func (p *PriceBook) Get(market models.Market, symbol string) (models.Ticker, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	t, ok := p.tickers[tickerKey(market, symbol)]
	return t, ok
}

func NormalizeBingXSymbol(raw string) string {
	// BTC-USDT -> BTC/USDT
	for i := 0; i < len(raw); i++ {
		if raw[i] == '-' {
			return raw[:i] + "/" + raw[i+1:]
		}
	}
	return raw
}

func BaseSymbol(normalized string) string {
	for i := 0; i < len(normalized); i++ {
		if normalized[i] == '/' {
			return normalized[:i]
		}
	}
	return normalized
}
