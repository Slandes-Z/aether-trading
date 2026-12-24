package okxexec

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"aether-v9/pkg/contracts"
)

func checkEntrySpec(instID string, spec instSpec, leverage int) error {
	if contracts.IsCore24Swap(instID) {
		return nil
	}
	dyn, ok := contracts.LookupDynamicInstrument(instID)
	if !ok || dyn.InstId != instID || !contracts.DynamicEntryAllowed(instID, time.Now().UnixMilli()) ||
		!positiveFinite(spec.ctVal) || !positiveFinite(spec.minSz) || !positiveFinite(spec.lotSz) || !positiveFinite(spec.tickSz) ||
		spec != specFor(instID) || leverage > dyn.MaxLever {
		return errors.New("BLOCKED [DYNAMIC_ENTRY_NOT_ALLOWED]: missing, changed, expired or unauthorized contract specification")
	}
	return nil
}

func checkEntryPrices(limit, stop float64, long bool, leverage int) error {
	if !positiveFinite(limit) || !positiveFinite(stop) || (long && stop >= limit) || (!long && stop <= limit) {
		return errors.New("BLOCKED [INVALID_SL]: stop and limit must be positive and strictly on the protective side")
	}
	distance := math.Abs(limit - stop)
	if distance/limit*float64(leverage) > contracts.MaxSingleMarginLossPct {
		return errors.New("BLOCKED [MARGIN_LOSS_CAP_EXCEEDED]: stop distance exceeds the margin loss cap")
	}
	liq := computeSimLiqPx(limit, long, leverage)
	if math.Abs(limit-liq)/distance < contracts.MinLiqSafetyRatio {
		return errors.New("BLOCKED [LIQ_SAFETY_FLOOR_BREACH]: insufficient liquidation distance")
	}
	return nil
}

// Keep just the reconciliation keys for the caller. Never echo subprocess
// diagnostics, order payloads, or an unverified fill into public error text.
func (r *OrderReceipt) unknown(reason string) (*OrderReceipt, error) {
	return &OrderReceipt{ClOrdId: r.ClOrdId, OrdId: r.OrdId, State: "unknown"}, fmt.Errorf("ORDER_STATUS_UNKNOWN: %s; reconcile before retrying", reason)
}

func (r *OrderReceipt) matches(row map[string]any, instID string) bool {
	if id := asString(row["instId"]); id != "" && id != instID {
		return false
	}
	cl := asString(row["clOrdId"])
	ord := asString(row["ordId"])
	if (cl != "" && cl != r.ClOrdId) || (ord != "" && r.OrdId != "" && ord != r.OrdId) {
		return false
	}
	return (ord != "" && ord == r.OrdId) || (cl != "" && cl == r.ClOrdId)
}

func (r *OrderReceipt) idArgs() []string {
	if r.OrdId != "" {
		return []string{"--ordId", r.OrdId}
	}
	return []string{"--clOrdId", r.ClOrdId}
}

func (a *Adapter) getOrder(ctx context.Context, instID string, r *OrderReceipt) (map[string]any, bool) {
	rows, err := a.runCliSlice(ctx, false, append([]string{"swap", "get", "--instId", instID}, r.idArgs()...)...)
	if err != nil || len(rows) != 1 || checkFirstRowSCode(rows, "swap get") != nil || !r.matches(rows[0], instID) {
		return nil, false
	}
	if r.OrdId == "" {
		r.OrdId = asString(rows[0]["ordId"])
	}
	return rows[0], true
}

// Terminal quantity must come from accFillSz. fillSz alone describes only
// the last execution and can understate a multi-fill order.
func (r *OrderReceipt) terminal(row map[string]any, requested float64) bool {
	state := strings.ToLower(strings.TrimSpace(asString(row["state"])))
	if state != "filled" && state != "canceled" && state != "cancelled" && state != "mmp_canceled" {
		return false
	}
	qty, err := strconv.ParseFloat(asString(row["accFillSz"]), 64)
	if err != nil || math.IsNaN(qty) || qty < 0 || qty < r.FillSz || qty > requested || asFloat(row["fillSz"]) > qty {
		return false
	}
	price := asFloat(row["avgPx"])
	if qty > 0 && !positiveFinite(price) && asFloat(row["fillSz"]) == qty {
		price = asFloat(row["fillPx"])
	}
	if qty > 0 && !positiveFinite(price) {
		return false
	}
	switch {
	case state == "filled" && qty != requested:
		return false
	case qty == requested:
		r.State = "filled"
	case qty > 0:
		r.State = "partially_filled_canceled"
	default:
		r.State = "canceled"
	}
	r.FillPx, r.FillSz = price, qty
	return true
}

func (a *Adapter) resolveEntry(ctx context.Context, instID, clID, closeSide string, stop, qty float64, rows []map[string]any, err error) (*OrderReceipt, error) {
	r := &OrderReceipt{ClOrdId: clID}
	if errors.Is(err, errWriteBlocked) {
		return nil, err
	}
	code, _ := firstRowStatus(rows)
	if err != nil || len(rows) != 1 || code == "" {
		return r.unknown("entry acknowledgement unavailable")
	}
	if code != "0" {
		if asString(rows[0]["ordId"]) != "" {
			return r.unknown("inconsistent entry rejection")
		}
		return nil, errors.New("entry rejected by exchange")
	}
	r.OrdId = asString(rows[0]["ordId"])
	if !r.matches(rows[0], instID) {
		return r.unknown("entry acknowledgement identity mismatch")
	}
	var final map[string]any
	for _, pause := range []time.Duration{80 * time.Millisecond, 220 * time.Millisecond, 500 * time.Millisecond, time.Second, 1200 * time.Millisecond} {
		select {
		case <-ctx.Done():
			return r.unknown("entry poll interrupted")
		case <-time.After(pause):
		}
		row, ok := a.getOrder(ctx, instID, r)
		if !ok {
			continue
		}
		if r.terminal(row, qty) {
			final = row
			break
		}
		// A terminal state with missing or inconsistent data cannot be
		// interpreted as permission to cancel an unrelated order.
		if state := asString(row["state"]); state != "live" && state != "partially_filled" {
			return r.unknown("invalid entry status")
		}
		// Never accept a later terminal report which loses known fills.
		r.FillSz = math.Max(r.FillSz, math.Max(asFloat(row["accFillSz"]), asFloat(row["fillSz"])))
	}
	if final == nil {
		if ctx.Err() != nil {
			return r.unknown("entry poll interrupted")
		}
		cancelRows, cancelErr := a.runCliSlice(ctx, true, append([]string{"swap", "cancel", instID}, r.idArgs()...)...)
		cancelCode, _ := firstRowStatus(cancelRows)
		cancelAck := cancelErr == nil && len(cancelRows) == 1 && cancelCode == "0" && r.matches(cancelRows[0], instID)
		// A cancel acknowledgement is never a terminal state. Conversely, a
		// concurrent full fill may be confirmed even when the cancel failed.
		row, ok := a.getOrder(ctx, instID, r)
		if !ok || !r.terminal(row, qty) {
			if !cancelAck {
				return r.unknown("cancel failed and entry is unresolved")
			}
			return r.unknown("entry not terminal after cancel")
		}
		final = row
	}
	if r.FillSz == 0 {
		return nil, errors.New("LIMIT_ORDER_UNFILLED_CANCELLED: confirmed cancellation with zero cumulative fill")
	}
	ids, ok := a.confirmEntryProtection(ctx, instID, closeSide, stop, r.FillSz)
	if !ok {
		return r.unknown("entry filled but full protective stop coverage unverified")
	}
	r.AlgoIds, r.AlgoId = ids, ids[0]
	r.Raw = map[string]any{"place": rows, "order": final}
	return r, nil
}

// An attached algo ID on a placement receipt is not evidence of coverage.
// A partial entry may settle without the expected attached stop. In that
// case use the existing zero-gap SL synchronizer on the verified position.
func (a *Adapter) confirmEntryProtection(ctx context.Context, instID, closeSide string, stop, filled float64) ([]string, bool) {
	algos, err := a.exchListProtectiveSlAlgosLocked(ctx, instID, closeSide)
	if err != nil {
		return nil, false
	}
	ids, covered := entryStopCoverage(algos, closeSide, stop, filled)
	if covered {
		return ids, true
	}
	if _, err := a.syncPositionSlLocked(ctx, instID, closeSide, stop); err != nil {
		return nil, false
	}
	algos, err = a.exchListProtectiveSlAlgosLocked(ctx, instID, closeSide)
	if err != nil {
		return nil, false
	}
	return entryStopCoverage(algos, closeSide, stop, filled)
}

func entryStopCoverage(algos []map[string]any, closeSide string, stop, filled float64) ([]string, bool) {
	var ids []string
	var covered float64
	for _, a := range algos {
		id := asString(a["algoId"])
		px := asFloat(a["slTriggerPx"])
		if id == "" || asString(a["state"]) != "live" || asString(a["side"]) != closeSide ||
			asString(a["slTriggerPxType"]) != "mark" || asString(a["slOrdPx"]) != "-1" ||
			!positiveFinite(px) || (closeSide == "sell" && px < stop) || (closeSide == "buy" && px > stop) {
			continue
		}
		size := asFloat(a["sz"])
		if asFloat(a["closeFraction"]) == 1 {
			size = filled
		}
		if !positiveFinite(size) {
			continue
		}
		covered += size
		ids = append(ids, id)
	}
	return ids, len(ids) > 0 && covered >= math.Nextafter(filled, 0)
}

// Never infer a full close from a submission acknowledgement or clear
// protective orders while the actual position is unknown.
func (a *Adapter) resolveClose(ctx context.Context, instID, clID, closeSide string, qty float64, rows []map[string]any, err error) (*OrderReceipt, error) {
	r := &OrderReceipt{ClOrdId: clID}
	if errors.Is(err, errWriteBlocked) {
		return nil, err
	}
	code, _ := firstRowStatus(rows)
	if err != nil || len(rows) != 1 || code == "" {
		return r.unknown("market close acknowledgement unavailable")
	}
	if code != "0" {
		// Only a definitive rejection allows a native full-close fallback.
		if asString(rows[0]["ordId"]) != "" {
			return r.unknown("inconsistent market close rejection")
		}
		// Do not grant blanket cancellation authority while exposure remains.
		result, err := a.runCliSlice(ctx, true, "swap", "close", "--instId", instID, "--mgnMode", "isolated")
		if errors.Is(err, errWriteBlocked) {
			return nil, err
		}
		if err != nil || len(result) != 1 || asString(result[0]["instId"]) != instID {
			return r.unknown("native close acknowledgement unavailable")
		}
		if checkFirstRowSCode(result, "swap close") != nil {
			return nil, errors.New("market and native close rejected by exchange")
		}
		r.Raw = result
	} else {
		r.OrdId = asString(rows[0]["ordId"])
		if !r.matches(rows[0], instID) {
			return r.unknown("market close acknowledgement identity mismatch")
		}
		select {
		case <-time.After(120 * time.Millisecond):
		case <-ctx.Done():
			return r.unknown("market close poll interrupted")
		}
		row, ok := a.getOrder(ctx, instID, r)
		if !ok || !r.terminal(row, qty) || r.State != "filled" {
			return r.unknown("market close fill not confirmed")
		}
		r.Raw = map[string]any{"place": rows, "order": row}
	}
	// Verify a flat position independently, even when an order was filled.
	positions, err := a.runCliSlice(ctx, false, "swap", "positions", instID)
	if err != nil {
		return r.unknown("position verification failed after close")
	}
	for _, p := range positions {
		size, err := strconv.ParseFloat(asString(p["pos"]), 64)
		if err != nil || size != 0 || asString(p["instId"]) != instID || checkFirstRowSCode([]map[string]any{p}, "positions") != nil {
			return r.unknown("position not verified flat after close")
		}
	}
	if liveAlgos, err := a.exchListProtectiveSlAlgosLocked(ctx, instID, closeSide); err == nil {
		for _, ao := range liveAlgos {
			if id := asString(ao["algoId"]); id != "" {
				_ = a.exchCancelSlAlgoLocked(ctx, instID, id)
			}
		}
	}
	r.FillSz, r.State = qty, "filled"
	return r, nil
}
