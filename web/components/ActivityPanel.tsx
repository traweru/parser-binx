"use client";

import { fmtTime, fmtUsd } from "@/lib/format";
import type { Call, WhaleEvent } from "@/lib/types";

export function ActivityPanel({
  calls,
  whales,
  onScan,
}: {
  calls: Call[];
  whales: WhaleEvent[];
  onScan?: (symbol: string) => void;
}) {
  return (
    <section className="activity">
      <div className="activity-col">
        <h2 className="section-title">Telegram calls</h2>
        <div className="table-wrap">
          {!calls.length ? (
            <div className="empty">Пока нет коллов из каналов</div>
          ) : (
            <table>
              <thead>
                <tr>
                  <th>Symbol</th>
                  <th>Side</th>
                  <th>Channel</th>
                  <th>Entry</th>
                  <th>Time</th>
                </tr>
              </thead>
              <tbody>
                {calls.slice(0, 20).map((c) => (
                  <tr key={c.id}>
                    <td className="mono">{c.symbol}</td>
                    <td>
                      <span className={`badge ${c.side === "LONG" ? "ok" : "no"}`}>{c.side}</span>
                    </td>
                    <td className="muted">@{c.channel}</td>
                    <td className="mono">{c.entry || "—"}</td>
                    <td className="mono muted">{fmtTime(c.createdAt)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>

      <div className="activity-col">
        <div className="whale-head" style={{ marginBottom: 10 }}>
          <h2 className="section-title" style={{ margin: 0 }}>Whales / snipers / bots</h2>
          {onScan ? (
            <button type="button" className="linkish" onClick={() => onScan("EVAA")}>
              scan EVAA
            </button>
          ) : null}
        </div>
        <div className="table-wrap">
          {!whales.length ? (
            <div className="empty">
              Нет событий. Сканер включается при спреде ≥ WHALE_SPREAD_PCT (5%), либо нажмите scan EVAA.
            </div>
          ) : (
            whales.slice(0, 8).map((ev) => (
              <div key={ev.id} className="whale-card">
                <div className="whale-head">
                  <strong className="mono">{ev.symbol}</strong>
                  <span className="badge">{ev.chainId}</span>
                  <span className="pct mono">{ev.spreadPct.toFixed(2)}%</span>
                  <span className="muted tiny">
                    buy {fmtUsd(ev.buyVolumeUsd)} / sell {fmtUsd(ev.sellVolumeUsd)}
                  </span>
                  <span className="muted tiny">{fmtTime(ev.detectedAt)}</span>
                  {onScan ? (
                    <button type="button" className="linkish" onClick={() => onScan(ev.symbol)}>
                      rescan
                    </button>
                  ) : null}
                  {ev.pairUrl ? (
                    <a href={ev.pairUrl} target="_blank" rel="noreferrer">
                      pair
                    </a>
                  ) : null}
                </div>
                <table>
                  <thead>
                    <tr>
                      <th>Wallet</th>
                      <th>Tag</th>
                      <th>Buy</th>
                      <th>Sell</th>
                      <th>Net</th>
                      <th>Tx</th>
                      <th>Side</th>
                    </tr>
                  </thead>
                  <tbody>
                    {ev.topWallets.slice(0, 8).map((w) => (
                      <tr key={w.address}>
                        <td className="mono">
                          {w.explorerUrl ? (
                            <a href={w.explorerUrl} target="_blank" rel="noreferrer">
                              {shortAddr(w.address)}
                            </a>
                          ) : (
                            shortAddr(w.address)
                          )}
                        </td>
                        <td>
                          <span className={`badge tag-${w.tag}`}>{w.tag}</span>
                        </td>
                        <td className="mono">{fmtUsd(w.buyUsd)}</td>
                        <td className="mono">{fmtUsd(w.sellUsd)}</td>
                        <td className="mono">{fmtUsd(w.netUsd)}</td>
                        <td className="mono">{w.txCount}</td>
                        <td>{w.dominantSide}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ))
          )}
        </div>
      </div>
    </section>
  );
}

function shortAddr(a: string): string {
  if (!a || a.length < 12) return a;
  return `${a.slice(0, 6)}…${a.slice(-4)}`;
}
