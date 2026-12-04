package telegram

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/traweru/parser-binx/internal/models"
)

// Ported/adapted from autoparser signal_parser.py

var (
	rePairSymbol = regexp.MustCompile(`(?i)\b([A-Z]{2,15})(?:/)?(USDT|USD)\b`)
	reHashSymbol = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])#([A-Z0-9]{2,15})\b`)
	reLooseSym   = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])([A-Z]{2,15})(?:$|[^A-Za-z0-9])`)
	reEntry      = regexp.MustCompile(`(?i)(?:entry|вход|enter)\s*[:\-]?\s*([\d]+(?:[.,]\d+)?)`)
	reSL         = regexp.MustCompile(`(?i)(?:sl|stop[\s\-]?loss|стоп)\s*[:\-]?\s*([\d]+(?:[.,]\d+)?)`)
	reTP         = regexp.MustCompile(`(?i)(?:tp|take[\s\-]?profit|тейк|цель|target)\s*[:\-]?\s*([\d]+(?:[.,]\d+)?)`)
	reSLPct      = regexp.MustCompile(`(?i)(?:sl|stop[\s\-]?loss|стоп)\s*[:\-]?\s*([\d]+(?:[.,]\d+)?)\s*%`)
	reTPPct      = regexp.MustCompile(`(?i)(?:tp|take[\s\-]?profit|тейк)\s*[:\-]?\s*([\d]+(?:[.,]\d+)?)\s*%`)
	reLev        = regexp.MustCompile(`(?i)(\d{1,3})\s*x`)
	reLong       = regexp.MustCompile(`(?i)(?:long|лонг|buy|покуп)`)
	reShort      = regexp.MustCompile(`(?i)(?:short|шорт|sell|продаж|прода)`)
)

var skipWords = map[string]struct{}{
	"LONG": {}, "SHORT": {}, "BUY": {}, "SELL": {}, "USDT": {}, "USD": {},
	"ENTRY": {}, "TARGET": {}, "STOP": {}, "TP": {}, "SL": {}, "HTTP": {},
	"HTTPS": {}, "WWW": {}, "THE": {}, "AND": {}, "FOR": {}, "SIGNAL": {},
	"LOSS": {}, "PROFIT": {}, "TAKE": {},
}

// ParseCall extracts LONG/SHORT call info from a channel message.
func ParseCall(text, channel string) (models.Call, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return models.Call{}, false
	}

	lowered := strings.ToLower(text)
	var side models.CallSide
	switch {
	case reLong.MatchString(lowered) && !reShort.MatchString(lowered):
		side = models.CallLong
	case reShort.MatchString(lowered) && !reLong.MatchString(lowered):
		side = models.CallShort
	case reLong.MatchString(lowered) && reShort.MatchString(lowered):
		li := reLong.FindStringIndex(lowered)
		si := reShort.FindStringIndex(lowered)
		if li != nil && (si == nil || li[0] < si[0]) {
			side = models.CallLong
		} else {
			side = models.CallShort
		}
	default:
		return models.Call{}, false
	}

	symbol := extractSymbol(text)
	if symbol == "" {
		return models.Call{}, false
	}

	entry := extractFloat(reEntry, text)
	sl := extractFloat(reSL, text)
	tp := extractFloat(reTP, text)
	slPct := extractFloat(reSLPct, text)
	tpPct := extractFloat(reTPPct, text)
	lev := 0
	if m := reLev.FindStringSubmatch(text); len(m) > 1 {
		lev, _ = strconv.Atoi(m[1])
	}

	targets := make([]float64, 0)
	if tp > 0 {
		targets = append(targets, tp)
	}
	for _, m := range regexp.MustCompile(`(?i)(?:tp\d+|цель\d*|target\d*)\s*[:\-]?\s*([\d]+(?:[.,]\d+)?)`).FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			if v := parseNum(m[1]); v > 0 {
				targets = append(targets, v)
			}
		}
	}

	return models.Call{
		Symbol:        symbol,
		Side:          side,
		Entry:         entry,
		StopLoss:      sl,
		StopLossPct:   slPct,
		TakeProfit:    tp,
		TakeProfitPct: tpPct,
		Targets:       targets,
		Leverage:      lev,
		Channel:       channel,
		RawText:       truncate(text, 500),
	}, true
}

func extractSymbol(text string) string {
	if m := rePairSymbol.FindStringSubmatch(strings.ToUpper(text)); len(m) > 1 {
		return m[1]
	}
	if m := reHashSymbol.FindStringSubmatch(text); len(m) > 1 {
		cand := strings.ToUpper(m[1])
		if _, skip := skipWords[cand]; !skip {
			return cand
		}
	}
	for _, m := range reLooseSym.FindAllStringSubmatch(text, -1) {
		cand := strings.ToUpper(m[1])
		if _, skip := skipWords[cand]; skip {
			continue
		}
		return cand
	}
	return ""
}

func extractFloat(re *regexp.Regexp, text string) float64 {
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return 0
	}
	return parseNum(m[1])
}

func parseNum(s string) float64 {
	s = strings.ReplaceAll(s, ",", ".")
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
