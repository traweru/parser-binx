"use client";

import { startTransition, useDeferredValue, useEffect, useMemo, useState } from "react";
import { ActivityPanel } from "@/components/ActivityPanel";
import { SpreadTable } from "@/components/SpreadTable";
import { WalletsPanel } from "@/components/WalletsPanel";
import type { Call, Spread, Wallet, WhaleEvent } from "@/lib/types";

const API_URL = process.env.NEXT_PUBLIC_API_URL || "http://127.0.0.1:8080";
const WS_URL = process.env.NEXT_PUBLIC_WS_URL || "ws://127.0.0.1:8080/ws/spreads";
const HISTORY_LIMIT = 150;

type MarketFilter = "all" | "spot" | "futures";
type Tab = "market" | "wallets";

export default function HomePage() {
  const [live, setLive] = useState<Spread[]>([]);
  const [history, setHistory] = useState<Spread[]>([]);
  const [calls, setCalls] = useState<Call[]>([]);
  const [whales, setWhales] = useState<WhaleEvent[]>([]);
  const [wallets, setWallets] = useState<Wallet[]>([]);
  const [connected, setConnected] = useState(false);
  const [tab, setTab] = useState<Tab>("market");
  const [market, setMarket] = useState<MarketFilter>("all");
  const [minPct, setMinPct] = useState(1.5);
  const [onlyCalls, setOnlyCalls] = useState(false);
  const [updatedAt, setUpdatedAt] = useState<string>("—");
  const [scanSymbol, setScanSymbol] = useState("EVAA");

  useEffect(() => {
    let ws: WebSocket | null = null;
    let closed = false;
    let retry: ReturnType<typeof setTimeout> | undefined;

    const connect = () => {
      if (closed) return;
      ws = new WebSocket(WS_URL);
      ws.onopen = () => setConnected(true);
      ws.onclose = () => {
        setConnected(false);
        retry = setTimeout(connect, 2000);
      };
      ws.onerror = () => ws?.close();
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data);
          if (msg.type === "spreads" && Array.isArray(msg.payload)) {
            startTransition(() => {
              setLive(msg.payload);
              setUpdatedAt(new Date().toLocaleTimeString("ru-RU", { hour12: false }));
            });
          }
        } catch {
          /* ignore */
        }
      };
    };

    connect();
    return () => {
      closed = true;
      if (retry) clearTimeout(retry);
      ws?.close();
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    const loadCore = async () => {
      try {
        const [liveRes, histRes, callsRes, whalesRes] = await Promise.all([
          fetch(`${API_URL}/api/spreads/live`),
          fetch(`${API_URL}/api/spreads/history?minutes=5`),
          fetch(`${API_URL}/api/calls`),
          fetch(`${API_URL}/api/whales`),
        ]);
        if (cancelled) return;
        if (liveRes.ok) {
          const data = await liveRes.json();
          if (Array.isArray(data.spreads)) {
            startTransition(() => setLive(data.spreads));
          }
        }
        if (histRes.ok) {
          const data = await histRes.json();
          if (Array.isArray(data.spreads)) {
            startTransition(() => setHistory(data.spreads));
          }
        }
        if (callsRes.ok) {
          const data = await callsRes.json();
          if (Array.isArray(data.calls)) setCalls(data.calls);
        }
        if (whalesRes.ok) {
          const data = await whalesRes.json();
          if (Array.isArray(data.events)) setWhales(data.events);
        }
      } catch {
        /* backend may be starting */
      }
    };
    loadCore();
    const id = setInterval(loadCore, 5000);
    return () => {
      cancelled = true;
      clearInterval(id);
    };
  }, []);

  useEffect(() => {
    if (tab !== "wallets") return;
    let cancelled = false;
    const loadWallets = async () => {
      try {
        const walletsRes = await fetch(`${API_URL}/api/wallets?limit=200`);
        if (!walletsRes.ok || cancelled) return;
        const data = await walletsRes.json();
        if (Array.isArray(data.wallets)) {
          startTransition(() => setWallets(data.wallets));
        }
      } catch {
        /* ignore */
      }
    };
    loadWallets();
    const id = setInterval(loadWallets, 10000);
    return () => {
      cancelled = true;
      clearInterval(id);
    };
  }, [tab]);

  const liveRows = useMemo(() => {
    return live.filter((r) => {
      if (market !== "all" && r.market !== market) return false;
      if (r.spreadPct < minPct) return false;
      if (onlyCalls && !r.hasCall) return false;
      return true;
    });
  }, [live, market, minPct, onlyCalls]);

  const histRows = useMemo(() => {
    const filtered = history.filter((r) => {
      if (market !== "all" && r.market !== market) return false;
      if (r.spreadPct < minPct) return false;
      if (onlyCalls && !r.hasCall) return false;
      return true;
    });
    return filtered.length > HISTORY_LIMIT ? filtered.slice(0, HISTORY_LIMIT) : filtered;
  }, [history, market, minPct, onlyCalls]);

  const deferredLive = useDeferredValue(liveRows);
  const deferredHist = useDeferredValue(histRows);
  const deferredWallets = useDeferredValue(wallets);

  const onScan = async (symbol: string) => {
    try {
      const res = await fetch(`${API_URL}/api/whales/scan`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ symbol }),
      });
      if (res.ok) {
        const data = await res.json();
        if (data.event) {
          setWhales((prev) => [data.event, ...prev.filter((e) => e.id !== data.event.id)]);
        }
      }
    } catch {
      /* ignore */
    }
  };

  const switchTab = (next: Tab) => {
    if (next === tab) return;
    startTransition(() => setTab(next));
  };

  return (
    <main>
      <header className="header">
        <div>
          <h1 className="brand">Parser BinX</h1>
          <p className="sub">
            Спреды BingX ↔ DEX · киты/снайперы · Telegram коллы
          </p>
        </div>
        <div className="filters">
          <label>
            Market
            <select value={market} onChange={(e) => setMarket(e.target.value as MarketFilter)}>
              <option value="all">All</option>
              <option value="spot">Spot</option>
              <option value="futures">Futures</option>
            </select>
          </label>
          <label>
            Min spread %
            <input
              type="number"
              step="0.1"
              min="0"
              value={minPct}
              onChange={(e) => setMinPct(Number(e.target.value) || 0)}
            />
          </label>
          <label className="check">
            <input
              type="checkbox"
              checked={onlyCalls}
              onChange={(e) => setOnlyCalls(e.target.checked)}
            />
            Only Telegram calls
          </label>
        </div>
      </header>

      <div className="status">
        <span className={`dot ${connected ? "on" : ""}`} />
        <span>{connected ? "WebSocket connected" : "Reconnecting…"}</span>
        <span className="muted">updated {updatedAt}</span>
        <span className="muted">live {liveRows.length}</span>
        <span className="muted">whales {whales.length}</span>
      </div>

      <div className="tabs" role="tablist">
        <button
          type="button"
          role="tab"
          aria-selected={tab === "market"}
          className={`tab-btn ${tab === "market" ? "active" : ""}`}
          onClick={() => switchTab("market")}
        >
          Market
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === "wallets"}
          className={`tab-btn ${tab === "wallets" ? "active" : ""}`}
          onClick={() => switchTab("wallets")}
        >
          Wallets
        </button>
      </div>

      <div
        className="tab-panel"
        role="tabpanel"
        hidden={tab !== "market"}
        aria-hidden={tab !== "market"}
      >
        <h2 className="section-title">Live now</h2>
        <SpreadTable rows={deferredLive} empty="Пока нет спредов выше порога — ждём данные BingX/DEX." />

        <h2 className="section-title">Last 5 minutes</h2>
        <SpreadTable rows={deferredHist} empty="История за 5 минут пуста." />
      </div>

      <div
        className="tab-panel"
        role="tabpanel"
        hidden={tab !== "wallets"}
        aria-hidden={tab !== "wallets"}
      >
        <div className="filters" style={{ marginBottom: 14 }}>
          <label>
            Whale scan
            <input
              type="text"
              value={scanSymbol}
              onChange={(e) => setScanSymbol(e.target.value.toUpperCase())}
              placeholder="EVAA"
            />
          </label>
          <button
            type="button"
            className="linkish"
            style={{ marginTop: 18 }}
            onClick={() => onScan(scanSymbol || "EVAA")}
          >
            Scan wallets
          </button>
        </div>
        <ActivityPanel calls={calls} whales={whales} onScan={onScan} />
        <WalletsPanel wallets={deferredWallets} />
      </div>
    </main>
  );
}
