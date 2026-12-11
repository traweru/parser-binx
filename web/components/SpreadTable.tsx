"use client";

import { memo } from "react";
import type { Spread } from "@/lib/types";
import { directionLabel, fmtPrice, fmtTime, fmtUsd } from "@/lib/format";

function flag(ok: boolean | null | undefined, known = true): string {
  if (!known || ok === null || ok === undefined) return "?";
  return ok ? "YES" : "NO";
}

function flagClass(ok: boolean | null | undefined, known = true): string {
  if (!known || ok === null || ok === undefined) return "badge";
  return ok ? "badge ok" : "badge no";
}

export const SpreadTable = memo(function SpreadTable({
  rows,
  empty,
}: {
  rows: Spread[];
  empty: string;
}) {
  if (!rows.length) {
    return <div className="table-wrap"><div className="empty">{empty}</div></div>;
  }

  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Symbol</th>
            <th>Market</th>
            <th>Spread</th>
            <th>BingX</th>
            <th>DEX</th>
            <th>Trade</th>
            <th>Swap BingX</th>
            <th>Swap DEX</th>
            <th>Deposit</th>
            <th>Withdraw</th>
            <th>Arb Ready</th>
            <th>Call</th>
            <th>Time</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.market}-${r.symbol}-${r.seenAt}`}>
              <td className="mono">{r.symbol}</td>
              <td>
                <span className="badge">{r.market}</span>
              </td>
              <td className="pct mono">{r.spreadPct.toFixed(2)}%</td>
              <td className="mono">{fmtPrice(r.cexPrice)}</td>
              <td className="mono">{fmtPrice(r.dexPrice)}</td>
              <td className="links">
                {r.bingxTradeUrl ? (
                  <a href={r.bingxTradeUrl} target="_blank" rel="noreferrer">
                    BingX
                  </a>
                ) : (
                  <span className="muted">—</span>
                )}
                {" · "}
                {r.dexTradeUrl || r.pairUrl ? (
                  <a href={r.dexTradeUrl || r.pairUrl} target="_blank" rel="noreferrer">
                    DEX
                  </a>
                ) : (
                  <span className="muted">—</span>
                )}
              </td>
              <td>
                <span className={flagClass(r.bingxTradable)}>{flag(r.bingxTradable)}</span>
              </td>
              <td>
                <span className={flagClass(r.dexSwappable)}>{flag(r.dexSwappable)}</span>
              </td>
              <td title={r.depositNetworks?.join(", ") || undefined}>
                <span className={flagClass(r.depositEnable, r.depositKnown)}>
                  {flag(r.depositEnable, r.depositKnown)}
                </span>
                {r.depositNetworks?.length ? (
                  <span className="muted tiny"> {r.depositNetworks.slice(0, 2).join(",")}</span>
                ) : null}
              </td>
              <td>
                <span className={flagClass(r.withdrawEnable, r.depositKnown)}>
                  {flag(r.withdrawEnable, r.depositKnown)}
                </span>
              </td>
              <td title={r.arbBlockReason || undefined}>
                <span className={r.arbReady ? "badge ok" : "badge no"}>
                  {r.arbReady ? "YES" : "NO"}
                </span>
              </td>
              <td>
                {r.hasCall ? (
                  <span className="badge call">{r.callSide || "YES"}</span>
                ) : (
                  <span className="muted">—</span>
                )}
              </td>
              <td className="mono muted">
                <div>{fmtTime(r.seenAt)}</div>
                <div className="tiny muted">{directionLabel(r.direction)}</div>
                <div className="tiny muted">{fmtUsd(r.dexLiquidity)} liq</div>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
});
