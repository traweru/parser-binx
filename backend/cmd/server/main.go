package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/traweru/parser-binx/internal/api"
	"github.com/traweru/parser-binx/internal/collectors"
	"github.com/traweru/parser-binx/internal/config"
	"github.com/traweru/parser-binx/internal/engine"
	"github.com/traweru/parser-binx/internal/store"
	"github.com/traweru/parser-binx/internal/telegram"
)

func main() {
	cfg := config.Load()
	settings := config.NewSettings(cfg.MinSpreadPct)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	st := store.New(cfg.RedisURL, cfg.HistoryMinutes)
	defer st.Close()

	wallets, err := store.NewWalletDB(cfg.WalletDBPath, cfg.PostgresURL)
	if err != nil {
		log.Fatalf("wallet db: %v", err)
	}
	defer wallets.Close()
	log.Printf("wallet db: %s (%s)", cfg.WalletDBPath, wallets.Stats())

	if chs, err := telegram.LoadChannelsFile(cfg.TGChannelsFile); err != nil {
		log.Printf("telegram channels file: %v", err)
	} else if len(chs) > 0 {
		for _, ch := range chs {
			st.AddChannel(ch)
		}
		log.Printf("telegram: loaded %d channels from %s", len(chs), cfg.TGChannelsFile)
	}
	if cfg.TGAPIID != "" && cfg.TGAPIHash != "" {
		log.Printf("telegram: TG_API_ID/HASH set (user-client listen can be added later; bot API active if token set)")
	}

	book := collectors.NewPriceBook()
	dex := collectors.NewDexCache(cfg.DexCacheSeconds, cfg.MinDEXLiquidity, cfg.MinDEXVolumeH24)
	meta := collectors.NewBingXMeta(cfg.BingXAPIKey, cfg.BingXAPISecret)
	quality := collectors.NewPoolQualityCache(15 * time.Minute)
	hub := api.NewHub()
	whales := engine.NewWhaleScanner(cfg, wallets)

	var alertFn engine.AlertFunc
	var tgBot *telegram.Bot
	if cfg.TelegramToken != "" {
		bot, err := telegram.New(cfg, settings, st)
		if err != nil {
			log.Printf("telegram disabled: %v", err)
		} else {
			tgBot = bot
			alertFn = bot.AlertSpreads
			go bot.Start()
			log.Printf("telegram alerts: chat=%d bands high/med/low/lfch=%.1f/%.1f/%.1f/%.1f topics spot=%d/%d/%d/%d fut=%d/%d/%d/%d",
				cfg.TelegramAlertChat,
				cfg.TelegramBandHigh, cfg.TelegramBandMedium, cfg.TelegramBandLow, cfg.TelegramBandLFCH,
				cfg.TelegramTopicSpotHigh, cfg.TelegramTopicSpotMedium, cfg.TelegramTopicSpotLow, cfg.TelegramTopicSpotLFCH,
				cfg.TelegramTopicFuturesHigh, cfg.TelegramTopicFuturesMedium, cfg.TelegramTopicFuturesLow, cfg.TelegramTopicFuturesLFCH,
			)
			if cfg.TelegramAlertChat == 0 {
				log.Println("telegram: TELEGRAM_ALERT_CHAT_ID empty — alerts will not be sent")
			}
		}
	} else {
		log.Println("telegram: TELEGRAM_BOT_TOKEN not set, bot disabled")
	}

	eng := engine.New(cfg, settings, book, dex, meta, st, hub, alertFn, whales, quality)
	go eng.Run(ctx)

	log.Printf("scan limits: dex=%d ws=%d whaleSpread>=%.1f%%", cfg.MaxDexSymbols, cfg.MaxWSSymbols, cfg.WhaleSpreadPct)
	if cfg.BingXAPIKey == "" {
		log.Println("bingx deposit checks: BINGX_API_KEY not set (trade status still works via public symbols)")
	}
	go meta.Run(ctx)
	go collectors.NewBingXSpot(book, cfg.MaxWSSymbols).Run(ctx)
	go collectors.NewBingXFutures(book, cfg.MaxWSSymbols).Run(ctx)

	srv := api.NewServer(cfg, st, hub, wallets, whales)
	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("http listening on %s", cfg.HTTPAddr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")
	if tgBot != nil {
		tgBot.Stop()
	}
	shutdownCtx, c2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer c2()
	_ = httpServer.Shutdown(shutdownCtx)
}
