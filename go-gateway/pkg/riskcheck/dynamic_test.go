package riskcheck

import (
	"testing"
	"time"

	"aether-v9/pkg/contracts"
)

func TestDynamicLinearUsdtSwapPreCheckAndSlotAccounting(t *testing.T) {
	contracts.ResetDynamicInstrumentsForTest()
	t.Cleanup(contracts.ResetDynamicInstrumentsForTest)

	nowMs := time.Now().UnixMilli()
	registered := contracts.PublishDynamicInstruments(contracts.DynamicInstrumentsFile{UpdatedAtMs: nowMs, CatalogUpdatedAtMs: nowMs, Instruments: []contracts.DynamicInstrumentSpec{
		{
			InstId:       "SPCX-USDT-SWAP",
			Base:         "SPCX",
			Group:        "US_EQUITY",
			Cluster:      "MEGA_TECH",
			IsCryptoBeta: false,
			CtVal:        1.0,
			LotSz:        0.01,
			MinSz:        0.01,
			TickSz:       0.01,
			MaxLever:     5,
			Vol24hUsd:    125_000_000,
			SpreadBps:    0.63,
			Active:       true,
		},
		{
			InstId:       "SOXL-USDT-SWAP",
			Base:         "SOXL",
			Group:        "US_EQUITY",
			Cluster:      "AI_SEMI",
			IsCryptoBeta: false,
			CtVal:        1.0,
			LotSz:        0.01,
			MinSz:        0.01,
			TickSz:       0.01,
			MaxLever:     5,
			Vol24hUsd:    860_000_000,
			SpreadBps:    1.2,
			Active:       true,
		},
	}})
	if registered != 1 {
		t.Fatalf("expected 1 registered dynamic swap (SOXL 3x ETF excluded), got %d", registered)
	}

	if _, ok := LookupInstrument("SOXL-USDT-SWAP"); ok {
		t.Fatalf("3x leveraged ETF SOXL-USDT-SWAP must be excluded from dynamic registry")
	}
	if _, ok := LookupInstrument("UNLISTED-USDT-SWAP"); ok {
		t.Fatalf("unregistered swap must not resolve")
	}

	acct := contracts.AccountState{
		TotalEqUsd:   1000.0,
		AvailUsdtUsd: 1000.0,
		UnitNav:      1.0,
		PeakUnitNav:  1.0,
		TwrDdPct:     1.0,
	}
	spcxQuote := contracts.LiveQuote{
		InstId:       "SPCX-USDT-SWAP",
		Bid1:         159.40,
		Ask1:         159.44,
		BidSz1:       200,
		AskSz1:       200,
		Depth5BidUsd: 150000,
		Depth5AskUsd: 150000,
		MarkPx:       159.42,
		LastPx:       159.42,
		Open24h:      152.00,
		TsMs:         1798038000000,
	}

	req := PreCheckRequest{
		Account: acct,
		Quote:   spcxQuote,
		Order: contracts.OrderCheckPayload{
			Action:   "OPEN",
			InstId:   "SPCX-USDT-SWAP",
			Side:     "long",
			SlPx:     154.60, // ~3.02% stop -> 5x leverage
			RiskPct:  0.020,
			MaxLever: 5,
		},
	}
	if denied := PreCheckOrder(req); denied.Allowed || denied.BlockCode != "DYNAMIC_ENTRY_BLOCKED" {
		t.Fatalf("dynamic not disabled by default: %+v", denied)
	}
	contracts.SetDynamicEntriesEnabled(true)
	res := PreCheckOrder(req)
	if !res.Allowed {
		t.Fatalf("expected SPCX-USDT-SWAP dynamic order allowed, got [%s] %s", res.BlockCode, res.BlockReason)
	}
	if res.Plan.Leverage != 5 {
		t.Fatalf("expected 5x leverage on ~3.0%% SPCX stop, got %dx", res.Plan.Leverage)
	}
	if res.Plan.MarginLossPct > contracts.MaxSingleMarginLossPct {
		t.Fatalf("marginLossPct %.4f exceeds 20%% cap", res.Plan.MarginLossPct)
	}

	// Verify dynamic US_EQUITY position counts toward MaxUsEquitySlots (4)
	positions := []contracts.TrackedPosition{
		{InstId: "SPCX-USDT-SWAP", Side: "long", Contracts: 1.0, EntryPx: 155, MarkPx: 159, CurrentSlPx: 156, SlCoveredContracts: 1.0, Leverage: 5, MarginUsd: 31},
		{InstId: "NVDA-USDT-SWAP", Side: "long", Contracts: 1.0, EntryPx: 140, MarkPx: 142, CurrentSlPx: 141, SlCoveredContracts: 1.0, Leverage: 5, MarginUsd: 28},
		{InstId: "AAPL-USDT-SWAP", Side: "long", Contracts: 1.0, EntryPx: 220, MarkPx: 222, CurrentSlPx: 221, SlCoveredContracts: 1.0, Leverage: 5, MarginUsd: 44},
		{InstId: "MSFT-USDT-SWAP", Side: "long", Contracts: 0.5, EntryPx: 410, MarkPx: 415, CurrentSlPx: 412, SlCoveredContracts: 0.5, Leverage: 5, MarginUsd: 41},
	}
	contracts.PublishDynamicInstruments(contracts.DynamicInstrumentsFile{})
	if denied := PreCheckOrder(req); denied.Allowed || denied.BlockCode != "DYNAMIC_ENTRY_BLOCKED" {
		t.Fatalf("retired swap can open: %+v", denied)
	}
	if result := PreCheckOrder(PreCheckRequest{Account: acct, Positions: positions, Order: contracts.OrderCheckPayload{Action: "FULL_CLOSE", InstId: "SPCX-USDT-SWAP", CloseFraction: 1}}); !result.Allowed {
		t.Errorf("retired swap must allow close: %+v", result)
	}
	snap := ComputePortfolioRisk(acct, positions)
	if snap.UsEquitySlots != 4 || snap.TotalSlots != 4 {
		t.Fatalf("expected 4 US_EQUITY slots including SPCX, got usEquity=%d total=%d", snap.UsEquitySlots, snap.TotalSlots)
	}

	blocked5th := PreCheckOrder(PreCheckRequest{
		Account:   acct,
		Positions: positions,
		Quote: contracts.LiveQuote{
			InstId:       "AMZN-USDT-SWAP",
			Bid1:         270.00,
			Ask1:         270.04,
			BidSz1:       200,
			AskSz1:       200,
			Depth5BidUsd: 150000,
			Depth5AskUsd: 150000,
			MarkPx:       270.02,
			LastPx:       270.02,
			Open24h:      268.00,
			TsMs:         1798038000000,
		},
		Order: contracts.OrderCheckPayload{
			Action:   "OPEN",
			InstId:   "AMZN-USDT-SWAP",
			Side:     "long",
			SlPx:     262.00,
			RiskPct:  0.020,
			MaxLever: 5,
		},
	})
	if blocked5th.Allowed || blocked5th.BlockCode != "MAX_US_EQUITY_SLOTS_REACHED" {
		t.Fatalf("expected 5th US_EQUITY slot blocked with MAX_US_EQUITY_SLOTS_REACHED, got allowed=%v code=%s", blocked5th.Allowed, blocked5th.BlockCode)
	}
}
