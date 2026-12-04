package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/models"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type walletKey struct {
	Address string
	ChainID string
}

type walletFile struct {
	Wallets []models.Wallet     `json:"wallets"`
	Events  []models.WhaleEvent `json:"events"`
}

// WalletDB persists sniper/whale wallets + events as JSON (no CGO).
type WalletDB struct {
	mode     string // "pg" | "json"
	db       *sql.DB
	mu       sync.RWMutex
	path     string
	wallets  map[walletKey]models.Wallet
	events   []models.WhaleEvent
	dirty    bool
	flushSch *time.Timer
}

func NewWalletDB(path, postgresURL string) (*WalletDB, error) {
	if strings.TrimSpace(postgresURL) != "" {
		db, err := sql.Open("pgx", postgresURL)
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if pingErr := db.PingContext(ctx); pingErr == nil {
				w := &WalletDB{
					mode: "pg",
					db:   db,
				}
				if err := w.migratePG(ctx); err == nil {
					return w, nil
				}
			}
			_ = db.Close()
		}
	}

	if path == "" {
		path = "data/wallets.json"
	}
	if strings.HasSuffix(strings.ToLower(path), ".db") {
		path = strings.TrimSuffix(path, filepath.Ext(path)) + ".json"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	w := &WalletDB{
		mode:    "json",
		path:    path,
		wallets: make(map[walletKey]models.Wallet),
		events:  make([]models.WhaleEvent, 0),
	}
	_ = w.load()
	return w, nil
}

func (w *WalletDB) Close() error {
	if w.mode == "pg" && w.db != nil {
		return w.db.Close()
	}
	w.mu.Lock()
	if w.flushSch != nil {
		w.flushSch.Stop()
		w.flushSch = nil
	}
	w.mu.Unlock()
	return w.flushNow()
}

func keyOf(chainID, address string) walletKey {
	return walletKey{
		Address: strings.ToLower(strings.TrimSpace(address)),
		ChainID: strings.ToLower(strings.TrimSpace(chainID)),
	}
}

func (w *WalletDB) load() error {
	if w.mode == "pg" {
		return nil
	}
	b, err := os.ReadFile(w.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var f walletFile
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wallets = make(map[walletKey]models.Wallet, len(f.Wallets))
	for _, wl := range f.Wallets {
		// drop heavy fields if any old payload had them
		w.wallets[keyOf(wl.ChainID, wl.Address)] = wl
	}
	w.events = make([]models.WhaleEvent, 0, len(f.Events))
	for _, ev := range f.Events {
		ev.Trades = nil // never keep raw trades on disk
		if len(ev.TopWallets) > 15 {
			ev.TopWallets = ev.TopWallets[:15]
		}
		w.events = append(w.events, ev)
	}
	return nil
}

func (w *WalletDB) scheduleFlush() {
	if w.mode == "pg" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dirty = true
	if w.flushSch != nil {
		return
	}
	w.flushSch = time.AfterFunc(2*time.Second, func() {
		_ = w.flushNow()
	})
}

func (w *WalletDB) Flush() error { return w.flushNow() }

func (w *WalletDB) flushNow() error {
	if w.mode == "pg" {
		return nil
	}
	w.mu.Lock()
	if w.flushSch != nil {
		w.flushSch.Stop()
		w.flushSch = nil
	}
	if !w.dirty && len(w.wallets) == 0 && len(w.events) == 0 {
		// still allow first create
	}
	w.dirty = false

	list := make([]models.Wallet, 0, len(w.wallets))
	for _, wl := range w.wallets {
		list = append(list, wl)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].TotalBuyUSD+list[i].TotalSellUSD > list[j].TotalBuyUSD+list[j].TotalSellUSD
	})
	// keep hottest wallets only
	const maxWallets = 2000
	if len(list) > maxWallets {
		list = list[:maxWallets]
		kept := make(map[walletKey]models.Wallet, maxWallets)
		for _, wl := range list {
			kept[keyOf(wl.ChainID, wl.Address)] = wl
		}
		w.wallets = kept
	}
	const maxEvents = 40
	if len(w.events) > maxEvents {
		w.events = w.events[:maxEvents]
	}
	events := make([]models.WhaleEvent, len(w.events))
	copy(events, w.events)
	for i := range events {
		events[i].Trades = nil
	}
	path := w.path
	w.mu.Unlock()

	f := walletFile{Wallets: list, Events: events}
	b, err := json.Marshal(f) // compact — smaller/faster than Indent
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (w *WalletDB) UpsertWalletFlow(chainID, address string, buyUSD, sellUSD float64, tag models.WalletTag, ts time.Time) error {
	if w.mode == "pg" {
		return w.upsertWalletFlowPG(chainID, address, buyUSD, sellUSD, tag, ts)
	}
	k := keyOf(chainID, address)
	if k.Address == "" || k.ChainID == "" {
		return nil
	}
	if tag == "" {
		tag = models.TagUnknown
	}
	now := time.Now().UTC()
	w.mu.Lock()
	cur, ok := w.wallets[k]
	if !ok {
		cur = models.Wallet{
			Address:   k.Address,
			ChainID:   k.ChainID,
			Tag:       tag,
			CreatedAt: now,
		}
	}
	cur.SeenCount++
	cur.TotalBuyUSD += buyUSD
	cur.TotalSellUSD += sellUSD
	cur.LastSeenAt = ts.UTC()
	if cur.LastSeenAt.IsZero() {
		cur.LastSeenAt = now
	}
	if cur.Tag == models.TagUnknown && tag != models.TagUnknown {
		cur.Tag = tag
	}
	cur.UpdatedAt = now
	w.wallets[k] = cur
	w.mu.Unlock()
	w.scheduleFlush()
	return nil
}

func (w *WalletDB) SetTag(chainID, address string, tag models.WalletTag, note string) error {
	if w.mode == "pg" {
		return w.setTagPG(chainID, address, tag, note)
	}
	k := keyOf(chainID, address)
	now := time.Now().UTC()
	w.mu.Lock()
	cur, ok := w.wallets[k]
	if !ok {
		cur = models.Wallet{Address: k.Address, ChainID: k.ChainID, CreatedAt: now}
	}
	cur.Tag = tag
	cur.Note = note
	cur.UpdatedAt = now
	w.wallets[k] = cur
	w.dirty = true
	w.mu.Unlock()
	return w.flushNow()
}

func (w *WalletDB) GetWallet(chainID, address string) (models.Wallet, bool) {
	if w.mode == "pg" {
		return w.getWalletPG(chainID, address)
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	wl, ok := w.wallets[keyOf(chainID, address)]
	return wl, ok
}

func (w *WalletDB) ListWallets(tag string, limit int) ([]models.Wallet, error) {
	if w.mode == "pg" {
		return w.listWalletsPG(tag, limit)
	}
	if limit <= 0 {
		limit = 100
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]models.Wallet, 0, len(w.wallets))
	for _, wl := range w.wallets {
		if tag != "" && tag != "all" && string(wl.Tag) != tag {
			continue
		}
		out = append(out, wl)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].TotalBuyUSD+out[i].TotalSellUSD > out[j].TotalBuyUSD+out[j].TotalSellUSD
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (w *WalletDB) SaveEvent(ev models.WhaleEvent, _ string) error {
	if w.mode == "pg" {
		return w.saveEventPG(ev)
	}
	ev.Trades = nil
	if len(ev.TopWallets) > 15 {
		ev.TopWallets = ev.TopWallets[:15]
	}
	w.mu.Lock()
	w.events = append([]models.WhaleEvent{ev}, w.events...)
	if len(w.events) > 40 {
		w.events = w.events[:40]
	}
	w.dirty = true
	w.mu.Unlock()
	return w.flushNow()
}

func (w *WalletDB) ListEvents(limit int) ([]models.WhaleEvent, error) {
	if w.mode == "pg" {
		return w.listEventsPG(limit)
	}
	if limit <= 0 {
		limit = 30
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]models.WhaleEvent, 0, limit)
	for i, ev := range w.events {
		if i >= limit {
			break
		}
		out = append(out, ev)
	}
	return out, nil
}

func (w *WalletDB) Stats() string {
	if w.mode == "pg" {
		var nW, nE int
		_ = w.db.QueryRow(`SELECT COUNT(*) FROM wallets`).Scan(&nW)
		_ = w.db.QueryRow(`SELECT COUNT(*) FROM whale_events`).Scan(&nE)
		return fmt.Sprintf("wallets=%d events=%d mode=postgres", nW, nE)
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return fmt.Sprintf("wallets=%d events=%d mode=json path=%s", len(w.wallets), len(w.events), w.path)
}

func (w *WalletDB) migratePG(ctx context.Context) error {
	_, err := w.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS wallets (
  address TEXT NOT NULL,
  chain_id TEXT NOT NULL,
  tag TEXT NOT NULL DEFAULT 'unknown',
  note TEXT NOT NULL DEFAULT '',
  seen_count INTEGER NOT NULL DEFAULT 0,
  total_buy_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
  total_sell_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
  last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY(address, chain_id)
);
CREATE TABLE IF NOT EXISTS whale_events (
  id TEXT PRIMARY KEY,
  symbol TEXT NOT NULL,
  chain_id TEXT NOT NULL,
  pair_address TEXT NOT NULL,
  pair_url TEXT NOT NULL,
  spread_pct DOUBLE PRECISION NOT NULL,
  market TEXT NOT NULL,
  buy_volume_usd DOUBLE PRECISION NOT NULL,
  sell_volume_usd DOUBLE PRECISION NOT NULL,
  top_wallets JSONB NOT NULL DEFAULT '[]'::jsonb,
  detected_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_whale_events_detected_at ON whale_events(detected_at DESC);
CREATE INDEX IF NOT EXISTS idx_wallets_volume ON wallets((total_buy_usd + total_sell_usd) DESC);
`)
	return err
}

func (w *WalletDB) upsertWalletFlowPG(chainID, address string, buyUSD, sellUSD float64, tag models.WalletTag, ts time.Time) error {
	if tag == "" {
		tag = models.TagUnknown
	}
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	_, err := w.db.Exec(`
INSERT INTO wallets(address, chain_id, tag, seen_count, total_buy_usd, total_sell_usd, last_seen_at, created_at, updated_at)
VALUES($1,$2,$3,1,$4,$5,$6,NOW(),NOW())
ON CONFLICT(address, chain_id) DO UPDATE SET
  seen_count = wallets.seen_count + 1,
  total_buy_usd = wallets.total_buy_usd + EXCLUDED.total_buy_usd,
  total_sell_usd = wallets.total_sell_usd + EXCLUDED.total_sell_usd,
  last_seen_at = EXCLUDED.last_seen_at,
  updated_at = NOW(),
  tag = CASE WHEN wallets.tag='unknown' AND EXCLUDED.tag!='unknown' THEN EXCLUDED.tag ELSE wallets.tag END
`, strings.ToLower(address), strings.ToLower(chainID), string(tag), buyUSD, sellUSD, ts)
	return err
}

func (w *WalletDB) setTagPG(chainID, address string, tag models.WalletTag, note string) error {
	_, err := w.db.Exec(`
INSERT INTO wallets(address, chain_id, tag, note, seen_count, total_buy_usd, total_sell_usd, last_seen_at, created_at, updated_at)
VALUES($1,$2,$3,$4,0,0,0,NOW(),NOW(),NOW())
ON CONFLICT(address, chain_id) DO UPDATE SET
  tag=EXCLUDED.tag, note=EXCLUDED.note, updated_at=NOW()
`, strings.ToLower(address), strings.ToLower(chainID), string(tag), note)
	return err
}

func (w *WalletDB) getWalletPG(chainID, address string) (models.Wallet, bool) {
	row := w.db.QueryRow(`
SELECT address, chain_id, tag, note, seen_count, total_buy_usd, total_sell_usd, last_seen_at, created_at, updated_at
FROM wallets WHERE address=$1 AND chain_id=$2
`, strings.ToLower(address), strings.ToLower(chainID))
	var wl models.Wallet
	var tag string
	err := row.Scan(&wl.Address, &wl.ChainID, &tag, &wl.Note, &wl.SeenCount, &wl.TotalBuyUSD, &wl.TotalSellUSD, &wl.LastSeenAt, &wl.CreatedAt, &wl.UpdatedAt)
	if err != nil {
		return models.Wallet{}, false
	}
	wl.Tag = models.WalletTag(tag)
	return wl, true
}

func (w *WalletDB) listWalletsPG(tag string, limit int) ([]models.Wallet, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if tag == "" || tag == "all" {
		rows, err = w.db.Query(`
SELECT address, chain_id, tag, note, seen_count, total_buy_usd, total_sell_usd, last_seen_at, created_at, updated_at
FROM wallets ORDER BY (total_buy_usd + total_sell_usd) DESC LIMIT $1`, limit)
	} else {
		rows, err = w.db.Query(`
SELECT address, chain_id, tag, note, seen_count, total_buy_usd, total_sell_usd, last_seen_at, created_at, updated_at
FROM wallets WHERE tag=$1 ORDER BY (total_buy_usd + total_sell_usd) DESC LIMIT $2`, tag, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Wallet, 0)
	for rows.Next() {
		var wl models.Wallet
		var t string
		if err := rows.Scan(&wl.Address, &wl.ChainID, &t, &wl.Note, &wl.SeenCount, &wl.TotalBuyUSD, &wl.TotalSellUSD, &wl.LastSeenAt, &wl.CreatedAt, &wl.UpdatedAt); err != nil {
			return nil, err
		}
		wl.Tag = models.WalletTag(t)
		out = append(out, wl)
	}
	return out, rows.Err()
}

func (w *WalletDB) saveEventPG(ev models.WhaleEvent) error {
	ev.Trades = nil
	if len(ev.TopWallets) > 15 {
		ev.TopWallets = ev.TopWallets[:15]
	}
	b, _ := json.Marshal(ev.TopWallets)
	_, err := w.db.Exec(`
INSERT INTO whale_events(id, symbol, chain_id, pair_address, pair_url, spread_pct, market, buy_volume_usd, sell_volume_usd, top_wallets, detected_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT(id) DO UPDATE SET
  spread_pct=EXCLUDED.spread_pct,
  buy_volume_usd=EXCLUDED.buy_volume_usd,
  sell_volume_usd=EXCLUDED.sell_volume_usd,
  top_wallets=EXCLUDED.top_wallets,
  detected_at=EXCLUDED.detected_at
`, ev.ID, ev.Symbol, ev.ChainID, ev.PairAddress, ev.PairURL, ev.SpreadPct, string(ev.Market), ev.BuyVolumeUSD, ev.SellVolumeUSD, b, ev.DetectedAt)
	return err
}

func (w *WalletDB) listEventsPG(limit int) ([]models.WhaleEvent, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := w.db.Query(`
SELECT id, symbol, chain_id, pair_address, pair_url, spread_pct, market, buy_volume_usd, sell_volume_usd, top_wallets, detected_at
FROM whale_events ORDER BY detected_at DESC LIMIT $1
`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.WhaleEvent, 0)
	for rows.Next() {
		var ev models.WhaleEvent
		var market string
		var topRaw []byte
		if err := rows.Scan(&ev.ID, &ev.Symbol, &ev.ChainID, &ev.PairAddress, &ev.PairURL, &ev.SpreadPct, &market, &ev.BuyVolumeUSD, &ev.SellVolumeUSD, &topRaw, &ev.DetectedAt); err != nil {
			return nil, err
		}
		ev.Market = models.Market(market)
		_ = json.Unmarshal(topRaw, &ev.TopWallets)
		out = append(out, ev)
	}
	return out, rows.Err()
}
