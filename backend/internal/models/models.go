package models

import "time"

type Market string

const (
	MarketSpot    Market = "spot"
	MarketFutures Market = "futures"
)

type Ticker struct {
	Symbol    string    `json:"symbol"`
	Market    Market    `json:"market"`
	Last      float64   `json:"last"`
	Bid       float64   `json:"bid"`
	Ask       float64   `json:"ask"`
	Volume24h float64   `json:"volume24h"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type DexPair struct {
	Symbol       string    `json:"symbol"`
	PriceUSD     float64   `json:"priceUsd"`
	Liquidity    float64   `json:"liquidity"`
	VolumeM5     float64   `json:"volumeM5"`
	VolumeH1     float64   `json:"volumeH1"`
	VolumeH24    float64   `json:"volumeH24"`
	ChainID      string    `json:"chainId"`
	DexID        string    `json:"dexId"`
	PairURL      string    `json:"pairUrl"`
	PairAddr     string    `json:"pairAddress"`
	TokenAddress string    `json:"tokenAddress,omitempty"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type Direction string

const (
	BuyDexSellCEX Direction = "buy_dex_sell_cex"
	BuyCEXSellDex Direction = "buy_cex_sell_dex"
)

type Spread struct {
	Symbol           string    `json:"symbol"`
	Market           Market    `json:"market"`
	CEXPrice         float64   `json:"cexPrice"`
	DEXPrice         float64   `json:"dexPrice"`
	SpreadPct        float64   `json:"spreadPct"`
	Direction        Direction `json:"direction"`
	CEXVolume        float64   `json:"cexVolume"`
	DEXLiq           float64   `json:"dexLiquidity"`
	DEXVolumeM5      float64   `json:"dexVolumeM5"`
	ChainID          string    `json:"chainId"`
	PairURL          string    `json:"pairUrl"`
	PairAddress      string    `json:"pairAddress,omitempty"`
	BingXTradeURL    string    `json:"bingxTradeUrl"`
	DexTradeURL      string    `json:"dexTradeUrl"`
	BingXTradable    bool      `json:"bingxTradable"`
	DexSwappable     bool      `json:"dexSwappable"`
	DepositEnable    *bool     `json:"depositEnable"`
	WithdrawEnable   *bool     `json:"withdrawEnable"`
	DepositNetworks  []string  `json:"depositNetworks,omitempty"`
	DepositKnown     bool      `json:"depositKnown"`
	ArbReady         bool      `json:"arbReady"`
	ArbBlockReason   string    `json:"arbBlockReason,omitempty"`
	HasCall          bool      `json:"hasCall"`
	CallSide         string    `json:"callSide,omitempty"`
	SeenAt           time.Time `json:"seenAt"`
}

type CallSide string

const (
	CallLong  CallSide = "LONG"
	CallShort CallSide = "SHORT"
)

type Call struct {
	ID             string    `json:"id"`
	Symbol         string    `json:"symbol"`
	Side           CallSide  `json:"side"`
	Entry          float64   `json:"entry,omitempty"`
	StopLoss       float64   `json:"stopLoss,omitempty"`
	StopLossPct    float64   `json:"stopLossPct,omitempty"`
	TakeProfit     float64   `json:"takeProfit,omitempty"`
	TakeProfitPct  float64   `json:"takeProfitPct,omitempty"`
	Targets        []float64 `json:"targets,omitempty"`
	Leverage       int       `json:"leverage,omitempty"`
	Channel        string    `json:"channel"`
	RawText        string    `json:"rawText"`
	CreatedAt      time.Time `json:"createdAt"`
}
