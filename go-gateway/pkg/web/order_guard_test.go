package web

import (
	"testing"
	"time"

	"aether-v9/pkg/contracts"
	"aether-v9/pkg/ledger"
)

func TestDashboardReportsUnresolvedOrder(t *testing.T) {
	root := t.TempDir()
	cfg := &contracts.V9Config{}
	s := NewServer(root, cfg, nil)
	if err := ledger.NewManager(root, cfg).MarkLostReply("open", "ETH-USDT-SWAP"); err != nil {
		t.Fatal(err)
	}
	if !s.fallbackAccountStateFromDisk().PauseEntries {
		t.Fatal("offline account did not pause entries")
	}
	if got := s.buildDashboardData(time.Now().UnixMilli()).Meta.Status; got != ledger.OrderStatusUnknown {
		t.Fatalf("status=%q", got)
	}
}
