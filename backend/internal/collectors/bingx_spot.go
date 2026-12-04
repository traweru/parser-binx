package collectors

import (
	"context"
	"log"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

const (
	bingxSpotREST = "https://open-api.bingx.com/openApi/spot/v1/ticker/24hr"
	bingxSpotWS   = "wss://open-api-ws.bingx.com/market"
)

type BingXSpot struct {
	book    *PriceBook
	maxSubs int
}

func NewBingXSpot(book *PriceBook, maxSubs int) *BingXSpot {
	return &BingXSpot{book: book, maxSubs: maxSubs}
}

func (c *BingXSpot) Run(ctx context.Context) {
	_ = c.pollREST(ctx)
	go c.pollLoop(ctx)

	ws := &bingxWS{
		url:     bingxSpotWS,
		market:  models.MarketSpot,
		book:    c.book,
		maxSubs: c.maxSubs,
	}
	ws.run(ctx)
}

func (c *BingXSpot) pollLoop(ctx context.Context) {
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

func (c *BingXSpot) pollREST(ctx context.Context) []string {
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
	if err := fetchJSON(ctx, bingxSpotREST, &resp); err != nil {
		log.Printf("bingx spot rest: %v", err)
		return nil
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
			Market:    models.MarketSpot,
			Last:      last,
			Bid:       parseFloat(row.BidPrice.String()),
			Ask:       parseFloat(row.AskPrice.String()),
			Volume24h: vol,
			UpdatedAt: now,
		})
		symbols = append(symbols, row.Symbol)
	}
	log.Printf("bingx spot: loaded %d tickers", len(symbols))
	return symbols
}
