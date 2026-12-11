package collectors

import "strings"

// DexChainsForBingXNetworks maps BingX deposit network labels to DexScreener chainIds.
// Unknown labels (ICP, KAS, ADA, …) map to a best-effort chain id that may not exist
// on DexScreener — callers then correctly find no DEX pair for arb.
func DexChainsForBingXNetworks(networks []string) []string {
	seen := make(map[string]struct{}, len(networks)*2)
	out := make([]string, 0, len(networks))
	add := func(ids ...string) {
		for _, id := range ids {
			id = strings.ToLower(strings.TrimSpace(id))
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	for _, n := range networks {
		switch normalizeBingXNetwork(n) {
		case "ERC20", "ETH", "ETHEREUM":
			add("ethereum")
		case "BEP20", "BSC", "BNB":
			add("bsc")
		case "SOL", "SOLANA", "SPL":
			add("solana")
		case "BASE":
			add("base")
		case "ARBITRUM", "ARB", "ARBITRUMONE":
			add("arbitrum")
		case "OPTIMISM", "OP":
			add("optimism")
		case "MATIC", "POLYGON", "POL":
			add("polygon")
		case "AVAX", "AVAXC", "CCHAIN", "AVALANCHECCHAIN", "AVALANCHE":
			add("avalanche")
		case "CRO", "CRONOS":
			add("cronos")
		case "TRC20", "TRON", "TRX":
			add("tron")
		case "TON", "TONCOIN":
			add("ton")
		case "FTM", "FANTOM":
			add("fantom")
		case "LINEA":
			add("linea")
		case "SCROLL":
			add("scroll")
		case "ZKSYNC", "ZKSYNCERA":
			add("zksync")
		case "BLAST":
			add("blast")
		case "MANTLE":
			add("mantle")
		case "CELO":
			add("celo")
		case "KAVA":
			add("kava")
		case "MOONBEAM":
			add("moonbeam")
		case "MOONRIVER":
			add("moonriver")
		case "APTOS", "APT":
			add("aptos")
		case "SUI":
			add("sui")
		case "NEAR":
			add("near")
		case "STARKNET", "STARK":
			add("starknet")
		case "ICP", "DFINITY", "INTERNETCOMPUTER":
			add("icp")
		case "KAS", "KASPA":
			add("kaspa")
		case "ADA", "CARDANO":
			add("cardano")
		case "XDC", "XINFIN":
			add("xdc")
		case "DOT", "POLKADOT":
			add("polkadot")
		case "ATOM", "COSMOS":
			add("cosmos")
		default:
			// Last resort: lowercased label itself (may match DexScreener chainId).
			add(strings.ToLower(strings.TrimSpace(n)))
		}
	}
	return out
}

func normalizeBingXNetwork(n string) string {
	n = strings.ToUpper(strings.TrimSpace(n))
	n = strings.ReplaceAll(n, " ", "")
	n = strings.ReplaceAll(n, "-", "")
	n = strings.ReplaceAll(n, "_", "")
	return n
}

// ChainMatchesDeposit reports whether a DexScreener chainId is allowed by BingX deposit networks.
func ChainMatchesDeposit(chainID string, networks []string) bool {
	chainID = strings.ToLower(strings.TrimSpace(chainID))
	if chainID == "" || len(networks) == 0 {
		return false
	}
	for _, c := range DexChainsForBingXNetworks(networks) {
		if c == chainID {
			return true
		}
	}
	return false
}

// organicVolumeScore prefers recent real flow over washable 24h volume.
func organicVolumeScore(m5, h1, h24 float64) float64 {
	return m5*40 + h1*8 + h24
}
