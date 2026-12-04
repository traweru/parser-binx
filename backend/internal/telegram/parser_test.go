package telegram

import "testing"

func TestParseCallLong(t *testing.T) {
	text := "BTCUSDT LONG Entry 65000 TP 67000 SL 64000 20x"
	call, ok := ParseCall(text, "signals")
	if !ok {
		t.Fatal("expected parse ok")
	}
	if call.Symbol != "BTC" || call.Side != "LONG" {
		t.Fatalf("got %+v", call)
	}
	if call.Entry != 65000 {
		t.Fatalf("entry=%v", call.Entry)
	}
	if call.TakeProfit != 67000 || call.StopLoss != 64000 {
		t.Fatalf("tp/sl=%v/%v", call.TakeProfit, call.StopLoss)
	}
	if call.Leverage != 20 {
		t.Fatalf("lev=%v", call.Leverage)
	}
}

func TestParseCallShort(t *testing.T) {
	text := "#ETH шорт вход 3200 цель 3000"
	call, ok := ParseCall(text, "ru")
	if !ok {
		t.Fatal("expected parse ok")
	}
	if call.Symbol != "ETH" || call.Side != "SHORT" {
		t.Fatalf("got %+v", call)
	}
}

func TestParseCallReject(t *testing.T) {
	_, ok := ParseCall("market update without side", "x")
	if ok {
		t.Fatal("expected reject")
	}
}

func TestParseCallPairSlash(t *testing.T) {
	call, ok := ParseCall("SOL/USDT buy entry: 140 tp: 160 sl: 130", "x")
	if !ok || call.Symbol != "SOL" || call.Side != "LONG" {
		t.Fatalf("got ok=%v call=%+v", ok, call)
	}
}
