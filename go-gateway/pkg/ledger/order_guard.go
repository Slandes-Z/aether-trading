package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aether-v9/pkg/contracts"
	"aether-v9/pkg/okxexec"
)

const OrderStatusUnknown = "ORDER_STATUS_UNKNOWN"
const OrderReviewMessage = OrderStatusUnknown + ": do not retry. Verify final orders, fills, positions and stops at the venue, reconcile, then stop writers before manually clearing the reviewed state/ORDER_STATUS_UNKNOWN marker"

// An exclusive marker is written BEFORE dispatch. Neither a process restart,
// a successful balance refresh nor a circuit-breaker reset resolves an order.
type OrderGuard struct {
	manager *Manager
	path    string
	intent  OrderIntentRecord
}

func (m *Manager) reviewDir() string {
	return filepath.Join(m.legacyStateDir(), OrderStatusUnknown)
}

func (m *Manager) OrderReviewRequired() bool {
	entries, err := os.ReadDir(m.reviewDir())
	return len(entries) != 0 || (err != nil && !os.IsNotExist(err))
}

func closeMarker(instID string) string {
	return "close-" + url.PathEscape(strings.ToUpper(strings.TrimSpace(instID))) + ".json"
}

func (m *Manager) PendingClose(instID string) bool {
	for _, prefix := range []string{"", "rpc-"} {
		_, err := os.Lstat(filepath.Join(m.reviewDir(), prefix+closeMarker(instID)))
		if !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// A lost CLI reply may race with the daemon finishing its own marker.
// Use a separate file so that completion cannot remove the operator warning.
func (m *Manager) MarkLostReply(cmd, instID string) error {
	name := "rpc-entry.json"
	if cmd == "close" {
		name = "rpc-" + closeMarker(instID)
	} else if cmd == "sl" {
		name = "rpc-sl.json"
	}
	if err := os.MkdirAll(m.reviewDir(), 0700); err != nil {
		return err
	}
	return writeJsonAtomic(filepath.Join(m.reviewDir(), name), OrderIntentRecord{
		InstId: instID, Action: cmd, Status: OrderStatusUnknown,
		LastError: "no reliable daemon reply", UpdatedAtMs: time.Now().UnixMilli(),
	})
}

// An ambiguous entry blocks all new exposure. Only a pending close for the
// same instrument blocks a reduce-only close. Stop maintenance remains active.
func (m *Manager) BeginOrder(rec OrderIntentRecord) (*OrderGuard, error) {
	name := "entry.json"
	switch rec.Action {
	case "OPEN_PERP":
		if m.OrderReviewRequired() {
			return nil, errors.New(OrderReviewMessage)
		}
	case "CLOSE_PERP":
		if m.PendingClose(rec.InstId) {
			return nil, errors.New(OrderReviewMessage)
		}
		name = closeMarker(rec.InstId)
	default:
		return nil, errors.New("unsupported order action")
	}
	if err := os.MkdirAll(m.reviewDir(), 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(m.reviewDir(), name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return nil, errors.New(OrderReviewMessage)
	}
	if err != nil {
		return nil, err
	}
	rec.Status = "SUBMITTED"
	rec.CreatedAtMs = time.Now().UnixMilli()
	rec.UpdatedAtMs = rec.CreatedAtMs
	if err = json.NewEncoder(f).Encode(rec); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && rec.Action == "OPEN_PERP" {
		err = m.RecordOrderIntent(rec)
	}
	if err != nil {
		_ = os.Remove(path) // no dispatch has occurred
		return nil, fmt.Errorf("persist pre-dispatch order: %w", err)
	}
	return &OrderGuard{manager: m, path: path, intent: rec}, nil
}

// Finish removes the marker only after a definitive result and registration.
// A failed update still leaves the original SUBMITTED marker in place.
func (g *OrderGuard) Finish(receipt *okxexec.OrderReceipt, execErr error) error {
	rec := g.intent
	if receipt != nil {
		if rec.ClOrdId == "" {
			rec.ClOrdId = receipt.ClOrdId
		}
		rec.ExchangeOrdId = receipt.OrdId
		rec.FilledContracts, rec.FilledVwap = receipt.FillSz, receipt.FillPx
		rec.AlgoId, rec.SlAlgoIds = receipt.AlgoId, receipt.AlgoIds
	}
	rec.UpdatedAtMs = time.Now().UnixMilli()
	if receipt != nil && receipt.State == "unknown" && (execErr == nil || !strings.Contains(execErr.Error(), OrderStatusUnknown)) {
		execErr = errors.Join(errors.New(OrderStatusUnknown), execErr)
	}
	if execErr != nil {
		rec.LastError = execErr.Error()
		if strings.Contains(rec.LastError, OrderStatusUnknown) {
			rec.Status = OrderStatusUnknown
			markerErr := writeJsonAtomic(g.path, rec)
			intentErr := g.manager.RecordOrderIntent(rec)
			wakeErr := g.manager.AppendWakeEvents([]contracts.WakeEvent{{
				TsMs: rec.UpdatedAtMs, TsIso: time.UnixMilli(rec.UpdatedAtMs).UTC().Format(time.RFC3339Nano),
				Kind: OrderStatusUnknown, Priority: "CRITICAL", InstId: rec.InstId,
				Summary: fmt.Sprintf("%s %s clOrdId=%s ordId=%s %s", rec.Action, rec.InstId, rec.ClOrdId, rec.ExchangeOrdId, OrderReviewMessage),
			}})
			return errors.Join(fmt.Errorf("%s: %w", OrderReviewMessage, execErr), markerErr, intentErr, wakeErr)
		}
		if rec.Action == "OPEN_PERP" {
			rec.Status = "FAILED"
			execErr = errors.Join(execErr, g.manager.RecordOrderIntent(rec))
		}
	}
	if err := os.Remove(g.path); err != nil {
		return errors.Join(execErr, fmt.Errorf("%s: %w", OrderReviewMessage, err))
	}
	return execErr
}
