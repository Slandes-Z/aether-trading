package sentinel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aether-v9/pkg/contracts"
	"aether-v9/pkg/ledger"
	"aether-v9/pkg/okxexec"
)

type scriptedOrders struct {
	receipt       *okxexec.OrderReceipt
	err           error
	opens, closes int
}

func (s *scriptedOrders) OpenPositionForInst(context.Context, string, contracts.SizingPlan, string, string) (*okxexec.OrderReceipt, error) {
	s.opens++
	return s.receipt, s.err
}

func (s *scriptedOrders) CloseOrReducePosition(context.Context, string, string, float64) (*okxexec.OrderReceipt, error) {
	s.closes++
	return s.receipt, s.err
}

func orderIntent(t *testing.T, root, id string) ledger.OrderIntentRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "state/order_intents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Intents map[string]ledger.OrderIntentRecord
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Intents[id]
}

func testEntry(orders *scriptedOrders, led *ledger.Manager, inst, id string) (contracts.TrackedPosition, error) {
	_, pos, err := SubmitEntry(context.Background(), orders, led, contracts.SizingPlan{
		Contracts: 4, LimitPx: 3000, SlPx: 2910, Leverage: 3, RiskPct: .02, MarginUsd: 400,
	}, contracts.TrackedPosition{InstId: inst, Side: "long"}, id)
	return pos, err
}

func TestUnknownOrdersSurviveRestartWithoutBlockingOtherRiskReduction(t *testing.T) {
	root := t.TempDir()
	led := ledger.NewManager(root, nil)
	orders := &scriptedOrders{receipt: &okxexec.OrderReceipt{ClOrdId: "e1", OrdId: "venue1", State: "unknown"}, err: errors.New("ORDER_STATUS_UNKNOWN: missing final state")}
	if _, err := testEntry(orders, led, "ETH-USDT-SWAP", "e1"); err == nil || !strings.Contains(err.Error(), "reconcile") {
		t.Fatalf("missing warning: %v", err)
	}
	if intent := orderIntent(t, root, "e1"); intent.Status != ledger.OrderStatusUnknown || intent.ExchangeOrdId != "venue1" || intent.TargetContracts != 4 {
		t.Fatalf("lost submitted order: %+v", intent)
	}
	led = ledger.NewManager(root, nil)
	for _, resume := range []func() (contracts.AccountState, error){led.ConfirmDdReset, led.ConfirmSlStreakReview} {
		if acct, err := resume(); err != nil || !acct.PauseEntries {
			t.Fatalf("resume cleared unknown order: %+v, %v", acct, err)
		}
	}
	if _, err := testEntry(orders, led, "BTC-USDT-SWAP", "e2"); err == nil || orders.opens != 1 {
		t.Fatalf("unexpected new exposure: %v", err)
	}
	orders.receipt = &okxexec.OrderReceipt{ClOrdId: "c1", OrdId: "venue2", State: "unknown"}
	if _, err := SubmitClose(context.Background(), orders, led, "ETH-USDT-SWAP", "long", 1, "exit"); err == nil || orders.closes != 1 {
		t.Fatalf("reduce-only close should be attempted once: %v", err)
	}
	if intent := orderIntent(t, root, "c1"); intent.Status != ledger.OrderStatusUnknown || !intent.ReduceOnly || intent.ExchangeOrdId != "venue2" {
		t.Fatalf("lost unknown close: %+v", intent)
	}
	events, _, err := led.ReadWakeEventsSince(0)
	if err != nil || len(events) != 2 || events[1].Kind != ledger.OrderStatusUnknown || events[1].Priority != "CRITICAL" {
		t.Fatalf("missing warnings: %+v %v", events, err)
	}
	led = ledger.NewManager(root, nil)
	orders.receipt, orders.err = &okxexec.OrderReceipt{State: "filled", FillSz: 1}, nil
	if _, err := SubmitClose(context.Background(), orders, led, "eth-usdt-swap", "long", 1, "again"); err == nil || orders.closes != 1 {
		t.Fatalf("pending close retried: %v", err)
	}
	if _, err := SubmitClose(context.Background(), orders, led, "RETIRED-USDT-SWAP", "short", 1, "exit"); err != nil || orders.closes != 2 {
		t.Fatalf("unrelated risk reduction blocked: %v", err)
	}
	// Model the operator moving each reviewed marker out of the directory.
	dir := filepath.Join(root, "state", ledger.OrderStatusUnknown)
	if err := os.Remove(filepath.Join(dir, "entry.json")); err != nil {
		t.Fatal(err)
	}
	if !led.OrderReviewRequired() {
		t.Fatal("pending exit must continue to block entries")
	}
	if err := os.Remove(filepath.Join(dir, "close-ETH-USDT-SWAP.json")); err != nil {
		t.Fatal(err)
	}
	if err := CheckEntry(led, "BTC-USDT-SWAP"); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmedPartialEntryAndDefinitiveFailure(t *testing.T) {
	root := t.TempDir()
	led := ledger.NewManager(root, nil)
	orders := &scriptedOrders{err: errors.New("rejected")}
	if _, err := testEntry(orders, led, "ETH-USDT-SWAP", "rejected"); err == nil || led.OrderReviewRequired() || orderIntent(t, root, "rejected").Status != "FAILED" {
		t.Fatalf("definitive rejection left an unresolved order: %v", err)
	}
	orders.err = nil
	orders.receipt = &okxexec.OrderReceipt{ClOrdId: "part", OrdId: "123", State: "partially_filled_canceled", FillPx: 3000, FillSz: 1, AlgoId: "stop"}
	pos, err := testEntry(orders, led, "ETH-USDT-SWAP", "part")
	if err != nil || led.OrderReviewRequired() {
		t.Fatalf("partial entry: %v", err)
	}
	if pos.Contracts != 1 || pos.MarginUsd != 100 || pos.EntryRiskPct != .005 || pos.SlCoveredContracts != 1 {
		t.Fatalf("wrong exposure: %+v", pos)
	}
	if intent := orderIntent(t, root, "part"); intent.Status != "PARTIALLY_FILLED_CANCELED" || intent.TargetContracts != 4 || intent.FilledContracts != 1 {
		t.Fatalf("partial recorded as full: %+v", intent)
	}
}

func TestEntryPersistenceFailureIsNotRetryable(t *testing.T) {
	root := t.TempDir()
	led := ledger.NewManager(root, nil)
	if err := os.MkdirAll(filepath.Join(root, "state/v9/positions.json"), 0700); err != nil {
		t.Fatal(err)
	}
	orders := &scriptedOrders{receipt: &okxexec.OrderReceipt{ClOrdId: "full", OrdId: "venue", State: "filled", FillPx: 3000, FillSz: 4, AlgoId: "stop"}}
	if _, err := testEntry(orders, led, "ETH-USDT-SWAP", "full"); err == nil || !led.OrderReviewRequired() {
		t.Fatalf("failure to persist was ignored: %v", err)
	}
	if intent := orderIntent(t, root, "full"); intent.Status != ledger.OrderStatusUnknown || intent.FilledContracts != 4 {
		t.Fatalf("missing post-trade facts: %+v", intent)
	}
}

func TestDynamicEntriesRequireAuthorizationAndFreshPool(t *testing.T) {
	contracts.ResetDynamicInstrumentsForTest()
	t.Cleanup(contracts.ResetDynamicInstrumentsForTest)
	led := ledger.NewManager(t.TempDir(), nil)
	const id = "SYNTEST-USDT-SWAP"
	now := time.Now().UnixMilli()
	doc := contracts.DynamicInstrumentsFile{UpdatedAtMs: now, CatalogUpdatedAtMs: now, Instruments: []contracts.DynamicInstrumentSpec{{
		InstId: id, Base: "SYNTEST", Group: "CRYPTO", Cluster: "CRYPTO_MAJOR", IsCryptoBeta: true, CtVal: 2, LotSz: 1, MinSz: 1, TickSz: .01, MaxLever: 5, Vol24hUsd: 5_000_000, SpreadBps: 2, Active: true,
	}}}
	contracts.PublishDynamicInstruments(doc)
	orders := &scriptedOrders{}
	if _, err := testEntry(orders, led, id, "dynamic"); err == nil || orders.opens != 0 {
		t.Fatal("unexpected dynamic submission")
	}
	if err := CheckEntry(led, "BTC-USDT-SWAP"); err != nil {
		t.Fatal(err)
	}
	contracts.SetDynamicEntriesEnabled(true)
	if err := CheckEntry(led, id); err != nil {
		t.Fatal(err)
	}
	doc.UpdatedAtMs = now - contracts.DynamicPoolMaxAgeMs - 1
	doc.CatalogUpdatedAtMs = doc.UpdatedAtMs
	contracts.PublishDynamicInstruments(doc)
	if err := CheckEntry(led, id); err == nil {
		t.Fatal("stale forecast bypassed dynamic guard")
	}
}
