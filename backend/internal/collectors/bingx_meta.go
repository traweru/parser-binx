package collectors

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/models"
)

type CoinDepositInfo struct {
	Coin           string   `json:"coin"`
	DepositEnable  bool     `json:"depositEnable"`
	WithdrawEnable bool     `json:"withdrawEnable"`
	Networks       []string `json:"networks"`
}

type SymbolMeta struct {
	Tradable bool
}

type BingXMeta struct {
	mu           sync.RWMutex
	spot         map[string]SymbolMeta // BTC/USDT
	futures      map[string]SymbolMeta
	deposits     map[string]CoinDepositInfo // BTC
	apiKey       string
	apiSecret    string
	lastDeposit  time.Time
}

func NewBingXMeta(apiKey, apiSecret string) *BingXMeta {
	return &BingXMeta{
		spot:      make(map[string]SymbolMeta),
		futures:   make(map[string]SymbolMeta),
		deposits:  make(map[string]CoinDepositInfo),
		apiKey:    strings.TrimSpace(apiKey),
		apiSecret: strings.TrimSpace(apiSecret),
	}
}

func (m *BingXMeta) Run(ctx context.Context) {
	m.refreshSymbols(ctx)
	m.refreshDeposits(ctx)
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.refreshSymbols(ctx)
			m.refreshDeposits(ctx)
		}
	}
}

func (m *BingXMeta) refreshSymbols(ctx context.Context) {
	m.refreshSpot(ctx)
	m.refreshFutures(ctx)
}

func (m *BingXMeta) refreshSpot(ctx context.Context) {
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Symbols []struct {
				Symbol       string `json:"symbol"`
				Status       int    `json:"status"`
				APIStateBuy  bool   `json:"apiStateBuy"`
				APIStateSell bool   `json:"apiStateSell"`
			} `json:"symbols"`
		} `json:"data"`
	}
	if err := fetchJSON(ctx, "https://open-api.bingx.com/openApi/spot/v1/common/symbols", &resp); err != nil {
		log.Printf("bingx meta spot symbols: %v", err)
		return
	}
	next := make(map[string]SymbolMeta, len(resp.Data.Symbols))
	for _, s := range resp.Data.Symbols {
		sym := NormalizeBingXSymbol(s.Symbol)
		next[sym] = SymbolMeta{Tradable: s.Status == 1 && s.APIStateBuy && s.APIStateSell}
	}
	m.mu.Lock()
	m.spot = next
	m.mu.Unlock()
	log.Printf("bingx meta: spot symbols=%d", len(next))
}

func (m *BingXMeta) refreshFutures(ctx context.Context) {
	var resp struct {
		Code int `json:"code"`
		Data []struct {
			Symbol string     `json:"symbol"`
			Status int        `json:"status"`
			Trade  FlexString `json:"apiStateOpen"`
			Close  FlexString `json:"apiStateClose"`
		} `json:"data"`
	}
	// contracts endpoint
	url := "https://open-api.bingx.com/openApi/swap/v2/quote/contracts"
	if err := fetchJSON(ctx, url, &resp); err != nil {
		log.Printf("bingx meta futures contracts: %v", err)
		return
	}
	next := make(map[string]SymbolMeta, len(resp.Data))
	for _, s := range resp.Data {
		sym := NormalizeBingXSymbol(s.Symbol)
		openOK := isTruthy(s.Trade.String())
		closeOK := isTruthy(s.Close.String())
		tradable := s.Status == 1 && (openOK || closeOK || (s.Trade.String() == "" && s.Close.String() == ""))
		next[sym] = SymbolMeta{Tradable: tradable}
	}
	m.mu.Lock()
	m.futures = next
	m.mu.Unlock()
	log.Printf("bingx meta: futures contracts=%d", len(next))
}

func (m *BingXMeta) refreshDeposits(ctx context.Context) {
	if m.apiKey == "" || m.apiSecret == "" {
		return
	}
	params := url.Values{}
	params.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	// BingX signs the raw sorted key=value string (no URL-encoding).
	query := encodeSortedRaw(params)
	sig := signHMAC(m.apiSecret, query)
	endpoint := "https://open-api.bingx.com/openApi/wallets/v1/capital/config/getall?" + query + "&signature=" + sig

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return
	}
	req.Header.Set("X-BX-APIKEY", m.apiKey)

	resp, err := httpClient.Do(req)
	if err != nil {
		log.Printf("bingx deposit config: %v", err)
		return
	}
	defer resp.Body.Close()

	var body struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := decodeJSON(resp, &body); err != nil {
		log.Printf("bingx deposit config decode: %v", err)
		return
	}
	if body.Code != 0 {
		log.Printf("bingx deposit config api code=%d msg=%s", body.Code, body.Msg)
		return
	}
	var coins []struct {
		Coin        string `json:"coin"`
		Name        string `json:"name"`
		NetworkList []struct {
			Network        string `json:"network"`
			DepositEnable  any    `json:"depositEnable"`
			WithdrawEnable any    `json:"withdrawEnable"`
		} `json:"networkList"`
	}
	if len(body.Data) == 0 || string(body.Data) == "null" {
		log.Printf("bingx deposit config: empty data")
		return
	}
	if err := json.Unmarshal(body.Data, &coins); err != nil {
		log.Printf("bingx deposit config data decode: %v", err)
		return
	}
	next := make(map[string]CoinDepositInfo, len(coins))
	for _, c := range coins {
		info := CoinDepositInfo{Coin: strings.ToUpper(c.Coin)}
		nets := make([]string, 0)
		for _, n := range c.NetworkList {
			if anyBool(n.DepositEnable) {
				info.DepositEnable = true
				nets = append(nets, n.Network)
			}
			if anyBool(n.WithdrawEnable) {
				info.WithdrawEnable = true
			}
		}
		info.Networks = nets
		next[info.Coin] = info
	}
	if len(next) == 0 {
		log.Printf("bingx deposit config: parsed 0 coins, keeping previous cache")
		return
	}
	m.mu.Lock()
	m.deposits = next
	m.lastDeposit = time.Now().UTC()
	m.mu.Unlock()
	log.Printf("bingx meta: deposit configs=%d", len(next))
}

func (m *BingXMeta) SpotTradable(symbol string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if meta, ok := m.spot[symbol]; ok {
		return meta.Tradable
	}
	// if cache empty, assume tradable when ticker exists
	return len(m.spot) == 0
}

func (m *BingXMeta) FuturesTradable(symbol string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if meta, ok := m.futures[symbol]; ok {
		return meta.Tradable
	}
	return len(m.futures) == 0
}

func (m *BingXMeta) Tradable(market models.Market, symbol string) bool {
	if market == models.MarketFutures {
		return m.FuturesTradable(symbol)
	}
	return m.SpotTradable(symbol)
}

func (m *BingXMeta) Deposit(base string) (CoinDepositInfo, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	info, ok := m.deposits[strings.ToUpper(base)]
	return info, ok
}

func (m *BingXMeta) HasDepositAPI() bool {
	return m.apiKey != "" && m.apiSecret != ""
}

// HasDepositData is true only after a successful capital-config fetch.
func (m *BingXMeta) HasDepositData() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.deposits) > 0
}

func anyBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

func BingXTradeURL(market models.Market, symbol string) string {
	raw := toBingXSymbol(symbol) // BTC-USDT
	compact := strings.ReplaceAll(raw, "-", "")
	if market == models.MarketFutures {
		return fmt.Sprintf("https://bingx.com/en-us/perpetual/%s", raw)
	}
	return fmt.Sprintf("https://bingx.com/en-us/spot/%s", compact)
}

func encodeSorted(v url.Values) string {
	return encodeSortedRaw(v)
}

// encodeSortedRaw builds BingX canonical query string without URL-encoding values.
func encodeSortedRaw(v url.Values) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+v.Get(k))
	}
	return strings.Join(parts, "&")
}

func signHMAC(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func decodeJSON(resp *http.Response, dest any) error {
	if resp.StatusCode >= 300 {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dest)
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
