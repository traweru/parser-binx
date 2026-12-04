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

type Bot struct {
	cfg      config.Config
	settings *config.Settings
	store    *store.Store
	bot      *tele.Bot
	mu       sync.Mutex
	lastAlert map[string]time.Time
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
	}
	tb.register()
	return tb, nil
}

func (b *Bot) register() {
	b.bot.Handle("/start", b.cmdStart)
	b.bot.Handle("/status", b.cmdStatus)
	b.bot.Handle("/add_channel", b.cmdAddChannel)
	b.bot.Handle("/remove_channel", b.cmdRemoveChannel)
	b.bot.Handle("/list_channels", b.cmdListChannels)
	b.bot.Handle("/set_threshold", b.cmdSetThreshold)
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
	return c.Send("Parser BinX bot.\nCommands:\n/add_channel @name\n/remove_channel @name\n/list_channels\n/set_threshold 1.5\n/status")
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

// AlertSpreads sends de-duplicated alerts for strong spreads.
func (b *Bot) AlertSpreads(spreads []models.Spread) {
	if b.cfg.TelegramAlertChat == 0 {
		return
	}
	now := time.Now()
	for _, s := range spreads {
		if s.SpreadPct < b.settings.GetMinSpread() {
			continue
		}
		key := string(s.Market) + ":" + s.Symbol
		b.mu.Lock()
		last, ok := b.lastAlert[key]
		if ok && now.Sub(last) < 2*time.Minute {
			b.mu.Unlock()
			continue
		}
		b.lastAlert[key] = now
		b.mu.Unlock()

		text := fmt.Sprintf(
			"Spread %.2f%%\n%s %s\nBingX: %.6g\nDEX: %.6g\nDir: %s\nLiq: %.0f\n%s",
			s.SpreadPct, s.Market, s.Symbol, s.CEXPrice, s.DEXPrice, s.Direction, s.DEXLiq, s.PairURL,
		)
		_, _ = b.bot.Send(&tele.Chat{ID: b.cfg.TelegramAlertChat}, text)
	}
}
