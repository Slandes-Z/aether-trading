package okxexec

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aether-v9/pkg/contracts"
)

func TestDynamicEntryPrecisionAndExitAfterRetirement(t *testing.T) {
	contracts.ResetDynamicInstrumentsForTest()
	t.Cleanup(contracts.ResetDynamicInstrumentsForTest)
	a := newSimTestAdapter(t)
	const id = "SYNTEST-USDT-SWAP"
	step := 1e-8
	dyn := contracts.DynamicInstrumentSpec{InstId: id, Base: "SYNTEST", CtVal: 1, LotSz: step, MinSz: step, TickSz: step, MaxLever: 2, Active: true, Vol24hUsd: 25_000_000, SpreadBps: 1}
	plan := contracts.SizingPlan{Allowed: true, Contracts: 1.000000019, LimitPx: 0.00001234, SlPx: 0.00001210, Leverage: 2}
	open := func() error {
		_, err := a.OpenPositionForInst(context.Background(), id, plan, "long", "SYN1")
		return err
	}
	blocked := func() {
		t.Helper()
		if err := open(); err == nil || !strings.Contains(err.Error(), "DYNAMIC_ENTRY_NOT_ALLOWED") {
			t.Fatalf("unexpected dynamic entry result %v", err)
		}
	}
	blocked()
	contracts.RegisterDynamicInstruments([]contracts.DynamicInstrumentSpec{dyn}, true)
	contracts.SetDynamicEntriesEnabled(true)
	blocked()
	if price := formatPrice(id, plan.LimitPx); price != "0.00001234" {
		t.Fatalf("tiny price became %q", price)
	}
	if q, s := formatContractsFloor(id, plan.Contracts); q != 1.00000001 || s != "1.00000001" {
		t.Fatalf("size floor = %g %q", q, s)
	}
	if _, s := formatContractsFloor(id, math.Nextafter(step, 0)); s != "0" {
		t.Fatalf("rounded up a sub-unit quantity to %s", s)
	}
	now := time.Now().UnixMilli()
	doc := contracts.DynamicInstrumentsFile{UpdatedAtMs: now, CatalogUpdatedAtMs: now, Instruments: []contracts.DynamicInstrumentSpec{dyn}}
	contracts.PublishDynamicInstruments(doc)
	contracts.SetDynamicEntriesEnabled(false)
	blocked()
	contracts.SetDynamicEntriesEnabled(true)
	a.SetSimPrice(id, plan.LimitPx)
	if err := open(); err != nil {
		t.Fatal(err)
	}
	contracts.SetDynamicEntriesEnabled(false)
	blocked()
	if _, err := a.ClosePosition(context.Background(), id, "long", 1); err != nil {
		t.Fatalf("retired instrument exit failed: %v", err)
	}
	if a.CliCallCount() != 0 {
		t.Fatal("simulation invoked CLI")
	}
}

func TestRejectUnsafeWireOrdersBeforeAnyCli(t *testing.T) {
	a := identityTestAdapter(t, "live", "21")
	for _, tc := range []struct {
		size, entry, stop float64
		side              string
	}{
		{1, 1.004, 1.001, "long"}, {1, 1.001, 1.004, "short"}, {1, .004, .0039, "long"},
		{1, 1.056, 1.014, "long"}, // starts inside 4%, rounds to 1.06 and 1.01

		{1, math.NaN(), 1, "long"}, {math.Inf(1), 10, 9.8, "long"}, {0.009999999999999, 10, 9.8, "long"},
	} {
		p := contracts.SizingPlan{Allowed: true, Contracts: tc.size, LimitPx: tc.entry, SlPx: tc.stop, Leverage: 5}
		if _, err := a.OpenPositionForInst(context.Background(), "ETH-USDT-SWAP", p, tc.side, "BAD1"); err == nil || a.CliCallCount() != 0 {
			t.Fatalf("unsafe %+v dispatched: %v", tc, err)
		}
	}
}

// Every live-mode test uses a private temporary executable and synthetic
// payloads. Validate positional vs flag syntax against the pinned OKX CLI.
func orderTestAdapter(t *testing.T, scenario string) *Adapter {
	t.Helper()
	a := identityTestAdapter(t, "live", "21")
	if a.okxBin != filepath.Join(a.rootDir, "mock-okx") {
		t.Fatal("expected local mock only")
	}
	writeMockFile(t, a, "scenario", scenario)
	script := `#!/bin/sh
set -eu
[ "$1" = "--profile" ] && [ "$2" = "isolated-test" ] || exit 61
caseid=$(cat scenario)
echo "$3 $4" >> calls
case "$3 $4" in
 "account config") echo '[{"uid":"21","mainUid":"12","posMode":"net_mode","perm":"read_only,trade"}]' ;;
 "swap leverage") echo '[{"sCode":"0"}]' ;;
 "swap place")
   touch placed
   case "$caseid" in
    placeerr|closeerr) echo 'private-diagnostic 51277' >&2; exit 41 ;;
    reject|native) echo '[{"sCode":"51000","sMsg":"private-diagnostic"}]' ;;
    badack) echo '[]' ;;
    *) echo '[{"sCode":"0","ordId":"123"}]' ;;
   esac ;;
 "swap cancel")
   [ "$5 $6 $7" = "ETH-USDT-SWAP --ordId 123" ] || exit 42
   touch canceled
   case "$caseid" in
    cancelerr|racefill) echo 'private-diagnostic' >&2; exit 43 ;;
    cancelcode) echo '[{"sCode":"51400","ordId":"123"}]' ;;
    *) echo '[{"sCode":"0","ordId":"123"}]' ;;
   esac ;;
 "swap get")
   [ "$5 $6 $7 $8" = "--instId ETH-USDT-SWAP --ordId 123" ] || exit 44
   case "$caseid" in
    regressed)
      if [ ! -f canceled ]; then echo '[{"ordId":"123","state":"partially_filled","accFillSz":"1","avgPx":"3200"}]'
      else echo '[{"ordId":"123","state":"canceled","accFillSz":"0"}]'; fi ;;
    cancelerr) echo '[{"ordId":"123","state":"live","accFillSz":"0"}]' ;;
    cancelcode) echo '[{"ordId":"123","state":"partially_filled","accFillSz":"1","avgPx":"3200"}]' ;;
    badid) echo '[{"state":"filled","ordId":"999","avgPx":"3200","accFillSz":"2"}]' ;;
    earlycancel) echo '[{"state":"canceled","ordId":"123","accFillSz":"0"}]' ;;
    noacc) echo '[{"state":"canceled","ordId":"123","fillSz":"0"}]' ;;
    unprotected|repair) echo '[{"state":"canceled","ordId":"123","avgPx":"3200","accFillSz":"1","attachAlgoOrds":[{"attachAlgoId":"fake"}]}]' ;;
    closepartial) echo '[{"state":"partially_filled","ordId":"123","avgPx":"3200","accFillSz":"1"}]' ;;
    cancelok|racefill|readerror|late)
      if [ ! -f canceled ]; then echo '[{"state":"live","ordId":"123","accFillSz":"0"}]'
      elif [ "$caseid" = "readerror" ]; then exit 45
      elif [ "$caseid" = "cancelok" ]; then echo '[{"state":"canceled","ordId":"123","accFillSz":"0"}]'
      elif [ "$caseid" = "late" ]; then echo '[{"state":"canceled","ordId":"123","accFillSz":"1","avgPx":"3200"}]'
      else echo '[{"state":"filled","ordId":"123","accFillSz":"2","avgPx":"3200"}]'; fi ;;
    *) echo '[{"state":"filled","ordId":"123","accFillSz":"2","avgPx":"3200"}]' ;;
   esac ;;
 "swap positions")
   if [ -f placed ] && [ "$caseid" != "stillopen" ] && [ "$caseid" != "repair" ]; then echo '[]'
   elif [ "$caseid" = "repair" ]; then echo '[{"instId":"ETH-USDT-SWAP","pos":"1","markPx":"3200"}]'
   else echo '[{"instId":"ETH-USDT-SWAP","pos":"2","markPx":"3200"}]'; fi ;;
 "swap close")
   case "$*" in *--autoCxl*) exit 47 ;; esac
   echo '[{"instId":"ETH-USDT-SWAP","posSide":"net"}]' ;;
 "swap algo")
   if [ "$5" = "place" ]; then touch repaired; echo '[{"sCode":"0","algoId":"sl1"}]'
   elif [ "$caseid" = "unprotected" ] || { [ "$caseid" = "repair" ] && [ ! -f repaired ]; }; then echo '[]'
   else echo '[{"instId":"ETH-USDT-SWAP","algoId":"sl1","slTriggerPx":"3150","slTriggerPxType":"mark","slOrdPx":"-1","state":"live","sz":"1","side":"sell"},{"instId":"ETH-USDT-SWAP","algoId":"sl2","slTriggerPx":"3150","slTriggerPxType":"mark","slOrdPx":"-1","state":"live","sz":"1","side":"sell"}]'; fi ;;
 *) exit 46 ;;
esac
`
	if err := os.WriteFile(a.okxBin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestConfirmedAndUncertainOrders(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		close        bool
		fill         float64
	}{
		{"regressed", "unknown", false, 0}, {"cancelerr", "unknown", false, 0}, {"cancelcode", "unknown", false, 0}, {"readerror", "unknown", false, 0},
		{"cancelok", "LIMIT_ORDER_UNFILLED_CANCELLED", false, 0}, {"earlycancel", "LIMIT_ORDER_UNFILLED_CANCELLED", false, 0},
		{"racefill", "filled", false, 2}, {"late", "partially_filled_canceled", false, 1},
		{"unprotected", "unknown", false, 0}, {"repair", "partially_filled_canceled", false, 1},
		{"placeerr", "unknown", false, 0}, {"reject", "rejected", false, 0}, {"badack", "unknown", false, 0},
		{"badid", "unknown", false, 0}, {"noacc", "unknown", false, 0},
		{"closeerr", "unknown", true, 0}, {"closepartial", "unknown", true, 0}, {"stillopen", "unknown", true, 0},
		{"native", "filled", true, 2}, {"flat", "filled", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := orderTestAdapter(t, tc.name)
			var r *OrderReceipt
			var err error
			if tc.close {
				r, err = a.ClosePosition(context.Background(), "ETH-USDT-SWAP", "long", 1)
			} else {
				tp := 3300.0
				r, err = a.OpenPositionForInst(context.Background(), "ETH-USDT-SWAP", contracts.SizingPlan{Allowed: true, Contracts: 2, LimitPx: 3200, SlPx: 3150, Leverage: 2, TpPx: &tp}, "long", "TEST123")
			}
			log, readErr := os.ReadFile(filepath.Join(a.rootDir, "calls"))
			if readErr != nil || strings.Count(string(log), "swap place") != 1 {
				t.Fatalf("write attempts %s: %v", log, readErr)
			}
			if err != nil && strings.Contains(err.Error(), "private-diagnostic") {
				t.Fatal("unredacted diagnostic")
			}
			switch tc.status {
			case "unknown":
				if r == nil || r.State != "unknown" || r.ClOrdId == "" || err == nil || !strings.Contains(err.Error(), "ORDER_STATUS_UNKNOWN") {
					t.Fatalf("unresolved receipt=%+v error=%v", r, err)
				}
				if tc.close && (strings.Contains(string(log), "swap close") || strings.Contains(string(log), "swap algo")) {
					t.Fatalf("unverified close triggered another write or cleanup: %s", log)
				}
			case "filled", "partially_filled_canceled":
				if err != nil || r == nil || r.State != tc.status || r.FillSz != tc.fill || (!tc.close && len(r.AlgoIds) == 0) {
					t.Fatalf("receipt=%+v error=%v", r, err)
				}
			default:
				if err == nil || !strings.Contains(err.Error(), tc.status) {
					t.Fatalf("expected %s, got %+v %v", tc.status, r, err)
				}
			}
		})
	}
}

func TestEntryPollHonorsCanceledContext(t *testing.T) {
	a := orderTestAdapter(t, "unused")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := a.resolveEntry(ctx, "ETH-USDT-SWAP", "TEST123", "sell", 3150, 2, []map[string]any{{"sCode": "0", "ordId": "123"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "ORDER_STATUS_UNKNOWN") || r == nil || r.OrdId != "123" || a.CliCallCount() != 0 {
		t.Fatalf("receipt=%+v err=%v calls=%d", r, err, a.CliCallCount())
	}
}
