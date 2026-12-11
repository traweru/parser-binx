package collectors

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

var geckoNetworks = map[string]string{
	"ethereum":  "eth",
	"eth":       "eth",
	"bsc":       "bsc",
	"bnb":       "bsc",
	"polygon":   "polygon_pos",
	"arbitrum":  "arbitrum",
	"base":      "base",
	"optimism":  "optimism",
	"avalanche": "avax",
	"avax":      "avax",
	"solana":    "solana",
	"fantom":    "ftm",
	"blast":     "blast",
	"linea":     "linea",
	"scroll":    "scroll",
	"zksync":    "zksync",
	"ton":       "ton",
	"mantle":    "mantle",
	"sui":       "sui",
	"aptos":     "aptos",
	"starknet":  "starknet",
	"cronos":    "cro",
	"celo":      "celo",
}

func GeckoNetwork(chainID string) (string, bool) {
	n, ok := geckoNetworks[strings.ToLower(strings.TrimSpace(chainID))]
	return n, ok
}

type GeckoTrade struct {
	Kind      string
	TxHash    string
	Wallet    string
	VolumeUSD float64
	PriceUSD  float64
	Timestamp time.Time
}

func FetchPoolTrades(ctx context.Context, chainID, pairAddress string, minUSD float64) ([]GeckoTrade, error) {
	net, ok := GeckoNetwork(chainID)
	if !ok {
		return nil, fmt.Errorf("unsupported chain for gecko: %s", chainID)
	}
	if pairAddress == "" {
		return nil, fmt.Errorf("empty pair address")
	}
	// minUSD < 0 means use API default filter; 0 includes tiny trades (needed for wash checks).
	threshold := ""
	if minUSD >= 0 {
		threshold = strconv.FormatFloat(minUSD, 'f', 0, 64)
	} else {
		threshold = "50"
	}
	url := fmt.Sprintf(
		"https://api.geckoterminal.com/api/v2/networks/%s/pools/%s/trades?trade_volume_in_usd_greater_than=%s",
		net, pairAddress, threshold,
	)
	var resp struct {
		Data []struct {
			Attributes struct {
				Kind            string `json:"kind"`
				TxHash          string `json:"tx_hash"`
				TxFromAddress   string `json:"tx_from_address"`
				VolumeInUSD     string `json:"volume_in_usd"`
				PriceFromInUSD  string `json:"price_from_in_usd"`
				PriceToInUSD    string `json:"price_to_in_usd"`
				BlockTimestamp  string `json:"block_timestamp"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := fetchJSON(ctx, url, &resp); err != nil {
		return nil, err
	}
	out := make([]GeckoTrade, 0, len(resp.Data))
	for _, row := range resp.Data {
		a := row.Attributes
		vol := parseFloat(a.VolumeInUSD)
		price := parseFloat(a.PriceToInUSD)
		if price == 0 {
			price = parseFloat(a.PriceFromInUSD)
		}
		ts, _ := time.Parse(time.RFC3339, a.BlockTimestamp)
		side := strings.ToLower(a.Kind)
		if side != "buy" && side != "sell" {
			continue
		}
		out = append(out, GeckoTrade{
			Kind:      side,
			TxHash:    a.TxHash,
			Wallet:    strings.ToLower(a.TxFromAddress),
			VolumeUSD: vol,
			PriceUSD:  price,
			Timestamp: ts.UTC(),
		})
	}
	return out, nil
}

func ExplorerURL(chainID, address string) string {
	switch strings.ToLower(chainID) {
	case "bsc", "bnb":
		return "https://bscscan.com/address/" + address
	case "ethereum", "eth":
		return "https://etherscan.io/address/" + address
	case "base":
		return "https://basescan.org/address/" + address
	case "arbitrum":
		return "https://arbiscan.io/address/" + address
	case "polygon":
		return "https://polygonscan.com/address/" + address
	case "solana":
		return "https://solscan.io/account/" + address
	case "ton":
		return "https://tonviewer.com/" + address
	default:
		return ""
	}
}

func ClassifyWallet(txCount int, buyUSD, sellUSD float64) models.WalletTag {
	total := buyUSD + sellUSD
	avg := 0.0
	if txCount > 0 {
		avg = total / float64(txCount)
	}
	// many small trades -> bot/sniper
	if txCount >= 8 && avg > 0 && avg < 400 {
		return models.TagBot
	}
	if txCount >= 4 && avg > 0 && avg < 250 && buyUSD > sellUSD*1.5 {
		return models.TagSniper
	}
	// large net flow
	if total >= 5000 || (txCount <= 3 && total >= 1500) {
		return models.TagWhale
	}
	return models.TagUnknown
}
