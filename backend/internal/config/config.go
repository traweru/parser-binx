package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTPAddr           string
	RedisURL           string
	TelegramToken         string
	TelegramAlertChat     int64
	TelegramAlertHighPct  float64
	TelegramTopicVIP      int
	TelegramTopicRegular  int
	MinSpreadPct          float64
	MinCEXVolume       float64
	MinDEXLiquidity    float64
	DexCacheSeconds    int
	HistoryMinutes     int
	MaxDexSymbols      int
	MaxWSSymbols       int
	TGChannelsFile     string
	TGAPIID            string
	TGAPIHash          string
	BingXAPIKey        string
	BingXAPISecret     string
	WhaleSpreadPct     float64
	WhaleMinTradeUSD   float64
	WhaleLookbackMin   int
	WalletDBPath       string
	PostgresURL        string
	AllowedTGUserIDs   map[int64]struct{}
	SQLitePath         string
}

func Load() Config {
	_ = godotenv.Load()
	_ = godotenv.Load(".env")
	_ = godotenv.Load("../.env")
	_ = godotenv.Load("../../.env")


	cfg := Config{
		HTTPAddr:        getenv("HTTP_ADDR", ":8080"),
		RedisURL:        getenv("REDIS_URL", ""),
		TelegramToken:   getenv("TELEGRAM_BOT_TOKEN", ""),
		MinSpreadPct:    getenvFloat("MIN_SPREAD_PCT", 1.5),
		MinCEXVolume:    getenvFloat("MIN_CEX_VOLUME", 10000),
		MinDEXLiquidity: getenvFloat("MIN_DEX_LIQUIDITY", 25000),
		DexCacheSeconds: getenvInt("DEX_CACHE_SECONDS", 10),
		HistoryMinutes:  getenvInt("HISTORY_MINUTES", 5),
		MaxDexSymbols:   getenvInt("MAX_DEX_SYMBOLS", 250),
		MaxWSSymbols:    getenvInt("MAX_WS_SYMBOLS", 250),
		TGChannelsFile:  getenv("TG_CHANNELS_FILE", "tg_channels.txt"),
		TGAPIID:         getenv("TG_API_ID", ""),
		TGAPIHash:       getenv("TG_API_HASH", ""),
		BingXAPIKey:     getenv("BINGX_API_KEY", ""),
		BingXAPISecret:  getenv("BINGX_API_SECRET", ""),
		WhaleSpreadPct:   getenvFloat("WHALE_SPREAD_PCT", 5),
		WhaleMinTradeUSD: getenvFloat("WHALE_MIN_TRADE_USD", 100),
		WhaleLookbackMin: getenvInt("WHALE_LOOKBACK_MIN", 10),
		WalletDBPath:     getenv("WALLET_DB_PATH", "data/wallets.json"),
		PostgresURL:      getenv("POSTGRES_URL", ""),
		SQLitePath:      getenv("SQLITE_PATH", "data/app.db"),
		TelegramAlertChat:    getenvInt64("TELEGRAM_ALERT_CHAT_ID", 0),
		TelegramAlertHighPct: getenvFloat("TELEGRAM_ALERT_HIGH_PCT", 25),
		TelegramTopicVIP:     getenvInt("TELEGRAM_TOPIC_VIP", 0),
		TelegramTopicRegular: getenvInt("TELEGRAM_TOPIC_REGULAR", 0),
		AllowedTGUserIDs:     parseIDSet(getenv("TELEGRAM_ALLOWED_USERS", "")),
	}
	return cfg
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvFloat(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func getenvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return i
}

func getenvInt64(key string, def int64) int64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	i, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return i
}

func parseIDSet(raw string) map[int64]struct{} {
	out := make(map[int64]struct{})
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			continue
		}
		out[id] = struct{}{}
	}
	return out
}
