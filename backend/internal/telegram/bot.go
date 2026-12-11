package telegram

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/traweru/parser-binx/internal/config"
	"github.com/traweru/parser-binx/internal/models"
	"github.com/traweru/parser-binx/internal/store"
	tele "gopkg.in/telebot.v3"
)

type alertBand string

const (
	bandHigh   alertBand = "high"
	bandMedium alertBand = "medium"
	bandLow    alertBand = "low"
	bandLFCH   alertBand = "lfch"
)

const alertCooldown = 10 * time.Minute

type Bot struct {
	cfg       config.Config
	settings  *config.Settings
	store     *store.Store
	bot       *tele.Bot
	mu        sync.Mutex
	lastAlert map[string]time.Time // market:symbol -> last sent; cooldown blocks flicker/dupes
	topics    map[string]int       // "spot:high" -> thread id
}

func New(cfg config.Config, settings *config.Settings, st *store.Store) (*Bot, error) {
	if cfg.TelegramToken == "" {
		return nil, fmt.Errorf("TELEGRAM_BOT_TOKEN empty")
	}
	pref := tele.Settings{
		Token:  cfg.TelegramToken,
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
	}
	b, err := tele.NewBot(pref)
	if err != nil {
		return nil, err
	}
	tb := &Bot{
		cfg:       cfg,
		settings:  settings,
		store:     st,
		bot:       b,
		lastAlert: make(map[string]time.Time),
		topics:    topicMapFromConfig(cfg),
	}
	tb.register()
	return tb, nil
}

func topicMapFromConfig(cfg config.Config) map[string]int {
	return map[string]int{
		"spot:high":       cfg.TelegramTopicSpotHigh,
		"spot:medium":     cfg.TelegramTopicSpotMedium,
		"spot:low":        cfg.TelegramTopicSpotLow,
		"spot:lfch":       cfg.TelegramTopicSpotLFCH,
		"futures:high":    cfg.TelegramTopicFuturesHigh,
		"futures:medium":  cfg.TelegramTopicFuturesMedium,
		"futures:low":     cfg.TelegramTopicFuturesLow,
		"futures:lfch":    cfg.TelegramTopicFuturesLFCH,
	}
}

func topicKey(market models.Market, band alertBand) string {
	return string(market) + ":" + string(band)
}

func (b *Bot) register() {
	b.bot.Handle("/start", b.cmdStart)
	b.bot.Handle("/status", b.cmdStatus)
	b.bot.Handle("/add_channel", b.cmdAddChannel)
	b.bot.Handle("/remove_channel", b.cmdRemoveChannel)
	b.bot.Handle("/list_channels", b.cmdListChannels)
	b.bot.Handle("/set_threshold", b.cmdSetThreshold)
	b.bot.Handle("/setup_topics", b.cmdSetupTopics)
	b.bot.Handle("/chatid", b.cmdChatID)
	b.bot.Handle(tele.OnChannelPost, b.onChannelPost)
	b.bot.Handle(tele.OnText, b.onTextFallback)
}

func (b *Bot) Start() {
	log.Println("telegram: bot started")
	b.bot.Start()
}

func (b *Bot) Stop() {
	b.bot.Stop()
}

func (b *Bot) allowed(c tele.Context) bool {
	if len(b.cfg.AllowedTGUserIDs) == 0 {
		return true
	}
	if c.Sender() == nil {
		return false
	}
	_, ok := b.cfg.AllowedTGUserIDs[c.Sender().ID]
	return ok
}

func (b *Bot) cmdStart(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	return c.Send("Parser BinX bot.\nCommands:\n/add_channel @name\n/remove_channel @name\n/list_channels\n/set_threshold 1.5\n/status\n/chatid\n/setup_topics")
}

func (b *Bot) cmdStatus(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	live := b.store.Live()
	return c.Send(fmt.Sprintf("OK\nLive spreads: %d\nMin spread: %.2f%%\nChannels: %d\nCalls: %d",
		len(live), b.settings.GetMinSpread(), len(b.store.Channels()), len(b.store.Calls())))
}

func (b *Bot) cmdAddChannel(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	parts := strings.Fields(c.Text())
	if len(parts) < 2 {
		return c.Send("Usage: /add_channel @channel")
	}
	name := normalizeChannel(parts[1])
	b.store.AddChannel(name)
	return c.Send("Added channel: " + name)
}

func (b *Bot) cmdRemoveChannel(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	parts := strings.Fields(c.Text())
	if len(parts) < 2 {
		return c.Send("Usage: /remove_channel @channel")
	}
	name := normalizeChannel(parts[1])
	b.store.RemoveChannel(name)
	return c.Send("Removed: " + name)
}

func (b *Bot) cmdListChannels(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	chs := b.store.Channels()
	if len(chs) == 0 {
		return c.Send("No channels")
	}
	return c.Send("Channels:\n@" + strings.Join(chs, "\n@"))
}

func (b *Bot) cmdSetThreshold(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	parts := strings.Fields(c.Text())
	if len(parts) < 2 {
		return c.Send(fmt.Sprintf("Current: %.2f%%\nUsage: /set_threshold 1.5", b.settings.GetMinSpread()))
	}
	var v float64
	if _, err := fmt.Sscanf(parts[1], "%f", &v); err != nil || v <= 0 {
		return c.Send("Invalid number")
	}
	b.settings.SetMinSpread(v)
	return c.Send(fmt.Sprintf("Threshold set to %.2f%% (runtime; set MIN_SPREAD_PCT in .env for persist)", v))
}

func (b *Bot) cmdChatID(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	chat := c.Chat()
	if chat == nil {
		return c.Send("No chat")
	}
	thread := 0
	if msg := c.Message(); msg != nil {
		thread = msg.ThreadID
	}
	return c.Send(fmt.Sprintf("chat_id=%d\ntopic_id=%d\nType: %s", chat.ID, thread, chat.Type))
}

func (b *Bot) cmdSetupTopics(c tele.Context) error {
	if !b.allowed(c) {
		return c.Send("Access denied")
	}
	chat := c.Chat()
	if chat == nil {
		return c.Send("No chat")
	}
	if chat.Type != tele.ChatSuperGroup {
		return c.Send("Нужна супергруппа с Topics (форум).\n1) Создай группу → Topics → On\n2) Добавь бота админом (manage topics)\n3) Напиши /setup_topics в группе")
	}

	type spec struct {
		key  string
		name string
		env  string
	}
	specs := []spec{
		{"spot:high", "SPOT HIGH", "TELEGRAM_TOPIC_SPOT_HIGH"},
		{"spot:medium", "SPOT MEDIUM", "TELEGRAM_TOPIC_SPOT_MEDIUM"},
		{"spot:low", "SPOT LOW", "TELEGRAM_TOPIC_SPOT_LOW"},
		{"spot:lfch", "SPOT ЛФЧ (arb+50%)", "TELEGRAM_TOPIC_SPOT_LFCH"},
		{"futures:high", "FUTURES HIGH", "TELEGRAM_TOPIC_FUTURES_HIGH"},
		{"futures:medium", "FUTURES MEDIUM", "TELEGRAM_TOPIC_FUTURES_MEDIUM"},
		{"futures:low", "FUTURES LOW", "TELEGRAM_TOPIC_FUTURES_LOW"},
		{"futures:lfch", "FUTURES ЛФЧ (arb+50%)", "TELEGRAM_TOPIC_FUTURES_LFCH"},
	}

	ids := make(map[string]int, len(specs))
	var lines []string
	lines = append(lines, fmt.Sprintf("TELEGRAM_ALERT_CHAT_ID=%d", chat.ID))
	for _, sp := range specs {
		t, err := b.bot.CreateTopic(chat, &tele.Topic{Name: sp.name})
		if err != nil {
			return c.Send("Ошибка создания темы " + sp.name + ": " + err.Error() + "\n(бот = админ с Manage Topics)")
		}
		ids[sp.key] = t.ThreadID
		lines = append(lines, fmt.Sprintf("%s=%d", sp.env, t.ThreadID))
		_, _ = b.bot.Send(chat, sp.name+" — алерты этой ленты.", &tele.SendOptions{ThreadID: t.ThreadID})
	}

	b.mu.Lock()
	b.topics = ids
	b.mu.Unlock()

	return c.Send("Темы Finder-style созданы.\n" + strings.Join(lines, "\n") + "\nПропиши в .env и перезапусти бэкенд.")
}

func (b *Bot) onChannelPost(c tele.Context) error {
	msg := c.Message()
	if msg == nil || msg.Chat == nil {
		return nil
	}
	name := normalizeChannel(msg.Chat.Username)
	if name == "" {
		name = fmt.Sprintf("id:%d", msg.Chat.ID)
	}
	if !b.store.IsWatchedChannel(name) && !b.store.IsWatchedChannel(msg.Chat.Username) {
		// still allow if username matches with @
		return nil
	}
	call, ok := ParseCall(msg.Text, name)
	if !ok {
		return nil
	}
	call.ID = fmt.Sprintf("%d-%d", msg.Chat.ID, msg.ID)
	call.CreatedAt = time.Now().UTC()
	b.store.AddCall(call)
	log.Printf("telegram call: %s %s from @%s", call.Side, call.Symbol, name)
	return nil
}

func (b *Bot) onTextFallback(c tele.Context) error {
	// Allow forwarding sample texts in private chat for testing parse
	if c.Chat() == nil || c.Chat().Type != tele.ChatPrivate {
		return nil
	}
	if !b.allowed(c) {
		return nil
	}
	call, ok := ParseCall(c.Text(), "dm")
	if !ok {
		return nil
	}
	call.ID = fmt.Sprintf("dm-%d", time.Now().UnixNano())
	call.CreatedAt = time.Now().UTC()
	b.store.AddCall(call)
	return c.Send(fmt.Sprintf("Parsed: %s %s", call.Side, call.Symbol))
}

func normalizeChannel(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "@")
	s = strings.TrimPrefix(s, "https://t.me/")
	s = strings.TrimPrefix(s, "http://t.me/")
	if i := strings.Index(s, "/"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}

func (b *Bot) classifyBand(s models.Spread) (alertBand, bool) {
	high := b.cfg.TelegramBandHigh
	med := b.cfg.TelegramBandMedium
	low := b.cfg.TelegramBandLow
	lfch := b.cfg.TelegramBandLFCH
	if high <= 0 {
		high = 15
	}
	if med <= 0 {
		med = 7
	}
	if low <= 0 {
		low = 3
	}
	if lfch <= 0 {
		lfch = 50
	}
	// ЛФЧ = VIP mix: 100% arb (deposit+withdraw+swaps) AND spread >= 50%
	if s.ArbReady && s.SpreadPct >= lfch {
		return bandLFCH, true
	}
	switch {
	case s.SpreadPct >= high:
		return bandHigh, true
	case s.SpreadPct >= med:
		return bandMedium, true
	case s.SpreadPct >= low:
		return bandLow, true
	default:
		return "", false
	}
}

func futuresHint(s models.Spread) string {
	// Audience mostly shorts/longs futures off CEX↔DEX dislocation.
	switch s.Direction {
	case models.BuyCEXSellDex:
		// CEX cheaper than DEX → long CEX / short overpriced side conceptually
		return "Hint: CEX cheaper → LONG futures bias"
	case models.BuyDexSellCEX:
		return "Hint: CEX richer → SHORT futures bias"
	default:
		return ""
	}
}

// AlertSpreads routes by market (spot/futures) and band (high/medium/low/lfch).
func (b *Bot) AlertSpreads(spreads []models.Spread) {
	if b.cfg.TelegramAlertChat == 0 {
		return
	}
	for _, s := range spreads {
		band, ok := b.classifyBand(s)
		if !ok {
			continue
		}
		tk := topicKey(s.Market, band)
		b.mu.Lock()
		threadID := b.topics[tk]
		b.mu.Unlock()

		dep, wd := "?", "?"
		if s.DepositEnable != nil {
			if *s.DepositEnable {
				dep = "open"
			} else {
				dep = "closed"
			}
		}
		if s.WithdrawEnable != nil {
			if *s.WithdrawEnable {
				wd = "open"
			} else {
				wd = "closed"
			}
		}

		arbTag := "NO"
		if s.ArbReady {
			arbTag = "YES"
		}

		// Same coin: at most once per 10m. If spread flickered away and back sooner — skip.
		key := string(s.Market) + ":" + s.Symbol
		now := time.Now()
		b.mu.Lock()
		if last, ok := b.lastAlert[key]; ok && now.Sub(last) < alertCooldown {
			b.mu.Unlock()
			continue
		}
		b.mu.Unlock()

		bingURL := s.BingXTradeURL
		if bingURL == "" {
			bingURL = "https://bingx.com"
		}
		dexURL := s.DexTradeURL
		if dexURL == "" {
			dexURL = s.PairURL
		}
		if dexURL == "" {
			dexURL = "https://dexscreener.com"
		}

		bandLabel := strings.ToUpper(string(band))
		if band == bandLFCH {
			bandLabel = "ЛФЧ"
		}
		text := fmt.Sprintf(
			"[%s %s] %s %.2f%%\nBingX: %.6g | DEX: %.6g\nDir: %s | Liq: %.0f\nArb Ready: %s\nDeposit: %s | Withdraw: %s\nTradable: %v | DEX swap: %v",
			strings.ToUpper(string(s.Market)), bandLabel, s.Symbol, s.SpreadPct,
			s.CEXPrice, s.DEXPrice, s.Direction, s.DEXLiq, arbTag, dep, wd, s.BingXTradable, s.DexSwappable,
		)
		if hint := futuresHint(s); hint != "" && s.Market == models.MarketFutures {
			text += "\n" + hint
		}

		markup := &tele.ReplyMarkup{}
		btnBing := markup.URL("BingX", bingURL)
		btnDex := markup.URL("DexScreener", dexURL)
		markup.Inline(markup.Row(btnBing, btnDex))

		if threadID <= 1 {
			log.Printf("telegram alert skip [%s] %s: topic id not set (run /setup_topics)", tk, s.Symbol)
			continue
		}
		opts := &tele.SendOptions{
			ReplyMarkup:           markup,
			DisableWebPagePreview: true,
			ThreadID:              threadID,
		}
		if _, err := b.bot.Send(&tele.Chat{ID: b.cfg.TelegramAlertChat}, text, opts); err != nil {
			log.Printf("telegram alert send failed [%s] %s %.2f%%: %v", tk, s.Symbol, s.SpreadPct, err)
			continue
		}
		b.mu.Lock()
		b.lastAlert[key] = now
		b.mu.Unlock()
		log.Printf("telegram alert sent [%s] %s %.2f%% topic=%d", tk, s.Symbol, s.SpreadPct, threadID)
	}
}
