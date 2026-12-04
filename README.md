# Parser BinX — арбитраж BingX ↔ DexScreener

Go-бэкенд собирает цены BingX Spot/Futures и DexScreener, считает спреды и отдаёт их в Next.js UI (live + последние 5 минут). Telegram-бот парсит LONG/SHORT из whitelist-каналов и шлёт алерты.

## Стек

- Backend: Go, chi, gorilla/websocket, go-redis (опционально), telebot
- Frontend: Next.js 15 + TypeScript
- Redis: опционально (`REDIS_URL`); без него работает in-memory store

## Быстрый старт

### 1. Env

```bash
cp .env.example .env
```

При необходимости укажите `TELEGRAM_BOT_TOKEN` и `TELEGRAM_ALERT_CHAT_ID`.

### 2. Backend

```bash
cd backend
go run ./cmd/server
```

API: `http://127.0.0.1:8080`

- `GET /api/health`
- `GET /api/spreads/live`
- `GET /api/spreads/history?minutes=5`
- `GET /api/calls`
- `WS /ws/spreads`

### 3. Frontend

```bash
cd web
npm install
npm run dev
```

Откройте `http://localhost:3000`.

### Redis (опционально)

```bash
docker compose up -d
```

В `.env`: `REDIS_URL=redis://127.0.0.1:6379/0`

## Telegram

1. Создайте бота у @BotFather, вставьте токен в `.env`.
2. Добавьте бота админом в канал (для чтения постов).
3. Команды:
   - `/add_channel @name`
   - `/remove_channel @name`
   - `/list_channels`
   - `/set_threshold 1.5`
   - `/status`
4. В личке можно прислать текст сигнала — бот проверит парсер.

## Конфиг

| Переменная | По умолчанию | Описание |
|---|---|---|
| `MIN_SPREAD_PCT` | 1.5 | Мин. спред % |
| `MIN_CEX_VOLUME` | 10000 | Мин. объём BingX (quote) |
| `MIN_DEX_LIQUIDITY` | 25000 | Мин. ликвидность DEX USD |
| `HISTORY_MINUTES` | 5 | Окно истории |
| `MAX_DEX_SYMBOLS` | 250 | Сколько топ-монет греть на DexScreener |
| `MAX_WS_SYMBOLS` | 250 | Сколько символов на рынок в BingX WS |

Автоторговля **не** входит в v1. MEXC не используется.

## Ссылки и проверки в таблице

- **BingX** — ссылка на spot/perpetual контракт
- **DEX** — ссылка на пул DexScreener (свап)
- **Swap BingX** — пара торгуется (`status` + api buy/sell)
- **Swap DEX** — есть ликвидный пул
- **Deposit** — нужна `BINGX_API_KEY` + `BINGX_API_SECRET` (иначе `?`)

## Киты / снайперы / боты

При спреде ≥ `WHALE_SPREAD_PCT` (дефолт 5%) сканер тянет последние DEX-сделки через GeckoTerminal, агрегирует кошельки и пишет в БД:
- **Postgres**, если задан `POSTGRES_URL`
- иначе fallback в `data/wallets.json`

- UI блок рядом с Telegram calls
- теги: `whale` / `sniper` / `bot` / `seo` / `unknown` (авто + ручной `POST /api/wallets/tag`)
- `POST /api/whales/scan` `{"symbol":"EVAA"}` — принудительный скан

### Postgres

1. Установите PostgreSQL (v19 у вас подходит).
2. Создайте базу, например `parser_binx`.
3. В `.env` задайте:

```env
POSTGRES_URL=postgres://postgres:password@localhost:5432/parser_binx?sslmode=disable
```

Таблицы создаются автоматически при старте.

## Vercel (одностраничный фронт)

1. В Vercel укажите Root Directory = `web` (или деплойте из корня через `vercel.json`).
2. Env:
   - `NEXT_PUBLIC_API_URL` = публичный URL Go-бэкенда
   - `NEXT_PUBLIC_WS_URL` = `wss://.../ws/spreads`
   - `BACKEND_URL` = тот же backend (для rewrites)
3. Go-бэкенд на Vercel не хостится — нужен отдельный хост (VPS/Railway/Fly).
