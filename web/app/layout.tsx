import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Parser BinX — Spreads",
  description: "Live BingX ↔ DexScreener arbitrage spreads",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="ru">
      <body>{children}</body>
    </html>
  );
}
