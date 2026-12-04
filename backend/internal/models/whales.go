package models

import "time"

type WalletTag string

const (
	TagWhale  WalletTag = "whale"
	TagSniper WalletTag = "sniper"
	TagBot    WalletTag = "bot"
	TagSEO    WalletTag = "seo"
	TagUnknown WalletTag = "unknown"
)

type Wallet struct {
	Address     string     `json:"address"`
	ChainID     string     `json:"chainId"`
	Tag         WalletTag  `json:"tag"`
	Note        string     `json:"note,omitempty"`
	SeenCount   int        `json:"seenCount"`
	TotalBuyUSD float64    `json:"totalBuyUsd"`
	TotalSellUSD float64   `json:"totalSellUsd"`
	LastSeenAt  time.Time  `json:"lastSeenAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

type WhaleTrade struct {
	TxHash    string    `json:"txHash"`
	Wallet    string    `json:"wallet"`
	Side      string    `json:"side"` // buy|sell
	VolumeUSD float64   `json:"volumeUsd"`
	PriceUSD  float64   `json:"priceUsd"`
	Timestamp time.Time `json:"timestamp"`
}

type WhaleEvent struct {
	ID           string       `json:"id"`
	Symbol       string       `json:"symbol"`
	ChainID      string       `json:"chainId"`
	PairAddress  string       `json:"pairAddress"`
	PairURL      string       `json:"pairUrl"`
	SpreadPct    float64      `json:"spreadPct"`
	Market       Market       `json:"market"`
	BuyVolumeUSD float64      `json:"buyVolumeUsd"`
	SellVolumeUSD float64     `json:"sellVolumeUsd"`
	TopWallets   []WalletFlow `json:"topWallets"`
	Trades       []WhaleTrade `json:"trades,omitempty"`
	DetectedAt   time.Time    `json:"detectedAt"`
}

type WalletFlow struct {
	Address      string    `json:"address"`
	Tag          WalletTag `json:"tag"`
	BuyUSD       float64   `json:"buyUsd"`
	SellUSD      float64   `json:"sellUsd"`
	NetUSD       float64   `json:"netUsd"`
	TxCount      int       `json:"txCount"`
	ExplorerURL  string    `json:"explorerUrl"`
	DominantSide string    `json:"dominantSide"` // buy|sell|mixed
}
