package ledger

import (
	"os"
	"path/filepath"
	"testing"

	"aether-v9/pkg/contracts"
)

func TestAbandonedSubmissionsAndLostReplies(t *testing.T) {
	root := t.TempDir()
	cfg := &contracts.V9Config{}
	cfg.Paths.LegacyStateDir = "other"
	worker := NewManager(root, cfg)
	client := NewManager(root, cfg)
	rec := OrderIntentRecord{Action: "OPEN_PERP", InstId: "BTC-USDT-SWAP", ClOrdId: "one"}
	guard, err := worker.BeginOrder(rec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.BeginOrder(rec); err == nil {
		t.Fatal("overlapping order allowed")
	}
	var acct contracts.AccountState
	client.RefreshSentinelFlags(&acct)
	if !acct.PauseEntries {
		t.Fatal("abandoned pre-dispatch record not visible after restart")
	}
	if err := client.MarkLostReply("open", rec.InstId); err != nil {
		t.Fatal(err)
	}
	if err := guard.Finish(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !client.OrderReviewRequired() {
		t.Fatal("daemon completion erased independent RPC warning")
	}
	if err := client.MarkLostReply("close", rec.InstId); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.BeginOrder(OrderIntentRecord{Action: "CLOSE_PERP", InstId: rec.InstId}); err == nil {
		t.Fatal("unconfirmed RPC close retried")
	}
	if err := os.Remove(filepath.Join(root, "other", OrderStatusUnknown, "rpc-entry.json")); err != nil {
		t.Fatal(err)
	}
	if !worker.OrderReviewRequired() {
		t.Fatal("entry enabled with lost close reply")
	}
}

func TestNoEntryWhenGuardCannotBePersisted(t *testing.T) {
	root := t.TempDir()
	led := NewManager(root, nil)
	dir := filepath.Join(root, "state")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, OrderStatusUnknown), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if !led.OrderReviewRequired() {
		t.Fatal("unreadable review directory ignored")
	}
	if _, err := led.BeginOrder(OrderIntentRecord{Action: "OPEN_PERP", InstId: "BTC-USDT-SWAP", ClOrdId: "test"}); err == nil {
		t.Fatal("unprotected submission allowed")
	}
}
