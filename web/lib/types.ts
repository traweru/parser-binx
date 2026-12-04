export type Market = "spot" | "futures";

export type Spread = {
  symbol: string;
  market: Market;
  cexPrice: number;
  dexPrice: number;
  spreadPct: number;
  direction: "buy_dex_sell_cex" | "buy_cex_sell_dex";
  cexVolume: number;
  dexLiquidity: number;
  dexVolumeM5: number;
  chainId: string;
  pairUrl: string;
  pairAddress?: string;
  bingxTradeUrl: string;
  dexTradeUrl: string;
  bingxTradable: boolean;
  dexSwappable: boolean;
  depositEnable: boolean | null;
  withdrawEnable: boolean | null;
  depositNetworks?: string[];
  depositKnown: boolean;
  arbReady: boolean;
  arbBlockReason?: string;
  hasCall: boolean;
  callSide?: string;
  seenAt: string;
};

export type Call = {
  id: string;
  symbol: string;
  side: "LONG" | "SHORT";
  entry?: number;
  targets?: number[];
  channel: string;
  rawText: string;
  createdAt: string;
};

export type WalletTag = "whale" | "sniper" | "bot" | "seo" | "unknown";

export type WalletFlow = {
  address: string;
  tag: WalletTag;
  buyUsd: number;
  sellUsd: number;
  netUsd: number;
  txCount: number;
  explorerUrl: string;
  dominantSide: string;
};

export type WhaleEvent = {
  id: string;
  symbol: string;
  chainId: string;
  pairAddress: string;
  pairUrl: string;
  spreadPct: number;
  market: Market;
  buyVolumeUsd: number;
  sellVolumeUsd: number;
  topWallets: WalletFlow[];
  detectedAt: string;
};

export type Wallet = {
  address: string;
  chainId: string;
  tag: WalletTag;
  note?: string;
  seenCount: number;
  totalBuyUsd: number;
  totalSellUsd: number;
  lastSeenAt: string;
  createdAt: string;
  updatedAt: string;
};
