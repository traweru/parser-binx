"use client";

import { memo } from "react";
import { fmtTime, fmtUsd } from "@/lib/format";
import type { Wallet } from "@/lib/types";

export const WalletsPanel = memo(function WalletsPanel({ wallets }: { wallets: Wallet[] }) {
  return (
    <section>
      <h2 className="section-title">Wallet Database</h2>
      <div className="table-wrap">
        {!wallets.length ? (
          <div className="empty">Кошельки пока не накоплены</div>
        ) : (
          <table>
            <thead>
              <tr>
                <th>Wallet</th>
                <th>Chain</th>
                <th>Tag</th>
                <th>Seen</th>
                <th>Buy</th>
                <th>Sell</th>
                <th>Last Seen</th>
              </tr>
            </thead>
            <tbody>
              {wallets.slice(0, 200).map((w) => (
                <tr key={`${w.chainId}-${w.address}`}>
                  <td className="mono">{shortAddr(w.address)}</td>
                  <td>{w.chainId}</td>
                  <td>
                    <span className={`badge tag-${w.tag}`}>{w.tag}</span>
                  </td>
                  <td className="mono">{w.seenCount}</td>
                  <td className="mono">{fmtUsd(w.totalBuyUsd)}</td>
                  <td className="mono">{fmtUsd(w.totalSellUsd)}</td>
                  <td className="mono muted">{fmtTime(w.lastSeenAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </section>
  );
});

function shortAddr(a: string): string {
  if (!a || a.length < 12) return a;
  return `${a.slice(0, 6)}…${a.slice(-4)}`;
}
