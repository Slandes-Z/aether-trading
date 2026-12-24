package sentinel

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"aether-v9/pkg/contracts"
	"aether-v9/pkg/ledger"
	"aether-v9/pkg/okxexec"
)

// Both the direct CLI and daemon route manual and autonomous writes through
// these helpers so that a transport failure cannot turn into a second order.
type OrderExecutor interface {
	OpenPositionForInst(context.Context, string, contracts.SizingPlan, string, string) (*okxexec.OrderReceipt, error)
	CloseOrReducePosition(context.Context, string, string, float64) (*okxexec.OrderReceipt, error)
}

func CheckEntry(led *ledger.Manager, instID string) error {
	if led == nil {
		return errors.New("missing order ledger")
	}
	if led.OrderReviewRequired() {
		return errors.New(ledger.OrderReviewMessage)
	}
	if !contracts.IsCore24Swap(instID) && !contracts.DynamicEntryAllowed(instID, time.Now().UnixMilli()) {
		return errors.New("DYNAMIC_ENTRY_DISABLED: observe only, requires explicit opt-in and fresh verified ranking")
	}
	return nil
}

func SubmitEntry(ctx context.Context, okx OrderExecutor, led *ledger.Manager, plan contracts.SizingPlan, pos contracts.TrackedPosition, clOrdID string) (*okxexec.OrderReceipt, contracts.TrackedPosition, error) {
	if err := CheckEntry(led, pos.InstId); err != nil {
		return nil, pos, err
	}
	side := "buy"
	if strings.EqualFold(pos.Side, "short") {
		side = "sell"
	}
	guard, err := led.BeginOrder(ledger.OrderIntentRecord{
		ClOrdId: clOrdID, InstId: pos.InstId, Sleeve: "PERP", Side: side, PosSide: pos.Side,
		OrdType: "limit", IntentClass: "RISK_INCREASING", Action: "OPEN_PERP",
		TargetContracts: plan.Contracts, LimitTick: plan.LimitPx, StopTick: plan.SlPx,
		StopDistPx: math.Abs(plan.LimitPx - plan.SlPx), StopDistPct: plan.StopDistPct,
		RiskPct: plan.RiskPct, Leverage: plan.Leverage, MarginUsd: plan.MarginUsd, MaxRiskUsd: plan.RiskUsd,
		GenomeId: pos.GenomeId, Generation: pos.Generation, EntryReason: pos.EntryReason,
	})
	if err != nil {
		return nil, pos, err
	}
	execCtx, cancel := context.WithTimeout(okxexec.WithInstId(ctx, pos.InstId), 15*time.Second)
	receipt, err := okx.OpenPositionForInst(execCtx, pos.InstId, plan, pos.Side, clOrdID)
	cancel()
	if err == nil && (receipt == nil ||
		(receipt.State != "filled" && receipt.State != "partially_filled_canceled") ||
		!(receipt.FillSz > 0 && receipt.FillSz <= plan.Contracts && receipt.FillPx > 0) ||
		(receipt.AlgoId == "" && len(receipt.AlgoIds) == 0)) {
		err = errors.New(ledger.OrderStatusUnknown + ": incomplete fill or protective order receipt")
	}
	if err != nil {
		return receipt, pos, guard.Finish(receipt, err)
	}

	// Never register the unfilled remainder as exposure.
	pos.Contracts, pos.EntryPx = receipt.FillSz, receipt.FillPx
	pos.MarkPx, pos.BestPx, pos.WorstPx = pos.EntryPx, pos.EntryPx, pos.EntryPx
	pos.CurrentSlPx, pos.CurrentTpPx = plan.SlPx, plan.TpPx
	pos.InitialRiskDistPx = math.Abs(pos.EntryPx - plan.SlPx)
	pos.StopDistPct = pos.InitialRiskDistPx / pos.EntryPx
	pos.Leverage, pos.LiqPx = plan.Leverage, plan.LiqPx
	ratio := pos.Contracts / plan.Contracts
	pos.MarginUsd, pos.EntryRiskPct = plan.MarginUsd*ratio, plan.RiskPct*ratio
	if plan.LimitPx > 0 {
		pos.MarginUsd *= pos.EntryPx / plan.LimitPx
	}
	if plannedDist := math.Abs(plan.LimitPx - plan.SlPx); plannedDist > 0 {
		pos.EntryRiskPct *= pos.InitialRiskDistPx / plannedDist
	}
	pos.SlAlgoId, pos.SlAlgoIds = receipt.AlgoId, receipt.AlgoIds
	if len(pos.SlAlgoIds) == 0 {
		pos.SlAlgoIds = []string{receipt.AlgoId}
	}
	pos.SlCoveredContracts = pos.Contracts
	pos.OpenedAtMs = time.Now().UnixMilli()
	if err = led.RegisterEntryFill(pos, clOrdID, receipt.OrdId, plan.Contracts, receipt.State == "partially_filled_canceled"); err != nil {
		err = fmt.Errorf("%s: confirmed fill, local registration failed: %w", ledger.OrderStatusUnknown, err)
	}
	return receipt, pos, guard.Finish(receipt, err)
}

func SubmitClose(ctx context.Context, okx OrderExecutor, led *ledger.Manager, instID, posSide string, qty float64, reason string) (*okxexec.OrderReceipt, error) {
	if led == nil {
		return nil, errors.New("missing order ledger")
	}
	side := "sell"
	if strings.EqualFold(posSide, "short") {
		side = "buy"
	}
	guard, err := led.BeginOrder(ledger.OrderIntentRecord{
		InstId: instID, Sleeve: "PERP", Side: side, PosSide: posSide,
		OrdType: "market", IntentClass: "RISK_REDUCING", Action: "CLOSE_PERP",
		ReduceOnly: true, TargetContracts: qty, ExitReason: reason,
	})
	if err != nil {
		return nil, err
	}
	_ = led.RecordPendingExitReason(instID, reason, "")
	receipt, err := okx.CloseOrReducePosition(ctx, instID, posSide, qty)
	if err == nil && (receipt == nil || receipt.State != "filled" || !(receipt.FillSz > 0)) {
		err = errors.New(ledger.OrderStatusUnknown + ": unconfirmed full close")
	}
	if err == nil && receipt.OrdId != "" {
		_ = led.RecordPendingExitReason(instID, reason, receipt.OrdId)
	}
	return receipt, guard.Finish(receipt, err)
}
