package collectors

import (
	"context"
	"log"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

const (
	bingxFuturesREST = "https://open-api.bingx.com/openApi/swap/v2/quote/ticker"
	bingxFuturesWS   = "wss://open-api-swap.bingx.com/swap-market"
)

type BingXFutures struct {
	book    *PriceBook
	maxSubs int
}

func NewBingXFutures(book *PriceBook, maxSubs int) *BingXFutures {
	return &BingXFutures{book: book, maxSubs: maxSubs}
}

func (c *BingXFutures) Run(ctx context.Context) {
	_ = c.pollREST(ctx)
	go c.pollLoop(ctx)

	ws := &bingxWS{
		url:     bingxFuturesWS,
		market:  models.MarketFutures,
		book:    c.book,
		maxSubs: c.maxSubs,
	}
	ws.run(ctx)
}

func (c *BingXFutures) pollLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.pollREST(ctx)
		}
	}
}

func (c *BingXFutures) pollREST(ctx context.Context) []string {
	var resp struct {
		Code int `json:"code"`
		Data []struct {
			Symbol      string     `json:"symbol"`
			LastPrice   FlexString `json:"lastPrice"`
			BidPrice    FlexString `json:"bidPrice"`
			AskPrice    FlexString `json:"askPrice"`
			Volume      FlexString `json:"volume"`
			QuoteVolume FlexString `json:"quoteVolume"`
		} `json:"data"`
	}
	if err := fetchJSON(ctx, bingxFuturesREST, &resp); err != nil {
		// alternate shape: data may be object for single; try all tickers endpoint variant
		log.Printf("bingx futures rest: %v", err)
		return c.pollRESTAlt(ctx)
	}
	symbols := make([]string, 0, len(resp.Data))
	now := time.Now().UTC()
	for _, row := range resp.Data {
		if row.Symbol == "" {
			continue
		}
		last := parseFloat(row.LastPrice.String())
		if last <= 0 {
			continue
		}
		vol := parseFloat(row.QuoteVolume.String())
		if vol == 0 {
			vol = parseFloat(row.Volume.String())
		}
		c.book.Upsert(models.Ticker{
			Symbol:    NormalizeBingXSymbol(row.Symbol),
			Market:    models.MarketFutures,
			Last:      last,
			Bid:       parseFloat(row.BidPrice.String()),
			Ask:       parseFloat(row.AskPrice.String()),
			Volume24h: vol,
			UpdatedAt: now,
		})
		symbols = append(symbols, row.Symbol)
	}
	log.Printf("bingx futures: loaded %d tickers", len(symbols))
	return symbols
}

func (c *BingXFutures) pollRESTAlt(ctx context.Context) []string {
	url := "https://open-api.bingx.com/openApi/swap/v2/quote/price"
	var resp struct {
		Code int `json:"code"`
		Data []struct {
			Symbol string     `json:"symbol"`
			Price  FlexString `json:"price"`
		} `json:"data"`
	}
	if err := fetchJSON(ctx, url, &resp); err != nil {
		log.Printf("bingx futures alt rest: %v", err)
		return nil
	}
	symbols := make([]string, 0, len(resp.Data))
	now := time.Now().UTC()
	for _, row := range resp.Data {
		last := parseFloat(row.Price.String())
		if last <= 0 || row.Symbol == "" {
			continue
		}
		c.book.Upsert(models.Ticker{
			Symbol:    NormalizeBingXSymbol(row.Symbol),
			Market:    models.MarketFutures,
			Last:      last,
			UpdatedAt: now,
		})
		symbols = append(symbols, row.Symbol)
	}
	log.Printf("bingx futures alt: loaded %d prices", len(symbols))
	return symbols
}
