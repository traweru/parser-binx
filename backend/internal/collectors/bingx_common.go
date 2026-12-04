package collectors

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/traweru/parser-binx/internal/models"
)

var httpClient = &http.Client{Timeout: 20 * time.Second}

func fetchJSON(ctx context.Context, url string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("http %d: %s", resp.StatusCode, string(b))
	}
	return json.NewDecoder(resp.Body).Decode(dest)
}

func parseFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	case json.Number:
		f, _ := t.Float64()
		return f
	default:
		return 0
	}
}

func gunzipIfNeeded(data []byte) ([]byte, error) {
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		r, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(r)
	}
	return data, nil
}

type bingxWS struct {
	url     string
	market  models.Market
	book    *PriceBook
	maxSubs int
}

func toBingXSymbol(normalized string) string {
	for i := 0; i < len(normalized); i++ {
		if normalized[i] == '/' {
			return normalized[:i] + "-" + normalized[i+1:]
		}
	}
	return normalized
}

func (w *bingxWS) topSymbols() []string {
	tickers := w.book.ByMarket(w.market)
	sort.Slice(tickers, func(i, j int) bool {
		return tickers[i].Volume24h > tickers[j].Volume24h
	})
	limit := w.maxSubs
	if limit <= 0 {
		limit = 250
	}
	if len(tickers) < limit {
		limit = len(tickers)
	}
	out := make([]string, 0, limit)
	for _, t := range tickers[:limit] {
		out = append(out, toBingXSymbol(t.Symbol))
	}
	return out
}

func (w *bingxWS) run(ctx context.Context) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := w.connectOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		log.Printf("bingx %s ws disconnected: %v; reconnect in %s", w.market, err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (w *bingxWS) connectOnce(ctx context.Context) error {
	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	conn, _, err := dialer.DialContext(ctx, w.url, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	subs := w.topSymbols()
	log.Printf("bingx %s ws: subscribing %d symbols", w.market, len(subs))
	for _, sym := range subs {
		msg := map[string]any{
			"id":      fmt.Sprintf("%s-%d", sym, time.Now().UnixNano()),
			"reqType": "sub",
			"dataType": sym + "@ticker",
		}
		if err := conn.WriteJSON(msg); err != nil {
			return err
		}
	}

	conn.SetReadLimit(8 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		decoded, err := gunzipIfNeeded(data)
		if err != nil {
			continue
		}
		text := string(decoded)
		if strings.EqualFold(text, "Ping") || strings.Contains(text, `"ping"`) {
			_ = conn.WriteMessage(websocket.TextMessage, []byte("Pong"))
			continue
		}
		w.handleMessage(decoded)
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	}
}

func (w *bingxWS) handleMessage(data []byte) {
	var envelope struct {
		DataType string          `json:"dataType"`
		Data     json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return
	}
	if envelope.Data == nil {
		return
	}

	var payload map[string]any
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		// sometimes data is array
		var arr []map[string]any
		if err2 := json.Unmarshal(envelope.Data, &arr); err2 != nil || len(arr) == 0 {
			return
		}
		payload = arr[0]
	}

	symRaw, _ := payload["s"].(string)
	if symRaw == "" {
		symRaw, _ = payload["symbol"].(string)
	}
	if symRaw == "" && strings.Contains(envelope.DataType, "@") {
		symRaw = strings.Split(envelope.DataType, "@")[0]
	}
	if symRaw == "" {
		return
	}

	last := parseFloat(payload["c"])
	if last == 0 {
		last = parseFloat(payload["lastPrice"])
	}
	if last == 0 {
		last = parseFloat(payload["p"])
	}
	bid := parseFloat(payload["b"])
	ask := parseFloat(payload["a"])
	vol := parseFloat(payload["v"])
	if vol == 0 {
		vol = parseFloat(payload["volume"])
	}

	w.book.Upsert(models.Ticker{
		Symbol:    NormalizeBingXSymbol(symRaw),
		Market:    w.market,
		Last:      last,
		Bid:       bid,
		Ask:       ask,
		Volume24h: vol,
		UpdatedAt: time.Now().UTC(),
	})
}
