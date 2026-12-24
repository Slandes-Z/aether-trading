package market

import (
	"context"
	"testing"
)

func TestFeedOnCandlesSyncedCallback(t *testing.T) {
	f := &Feed{}
	var calls int
	var lastUpdated int

	f.SetOnCandlesSynced(func(_ context.Context, updated int) {
		calls++
		lastUpdated = updated
	})

	// Zero updated series should not invoke ReloadBars callback.
	f.notifyCandlesSynced(context.Background(), 0)
	if calls != 0 {
		t.Fatalf("expected 0 callback calls for updated=0, got %d", calls)
	}

	// Positive updated series must invoke ReloadBars callback with exact count.
	f.notifyCandlesSynced(context.Background(), 24)
	if calls != 1 || lastUpdated != 24 {
		t.Fatalf("expected 1 callback call with updated=24, got calls=%d updated=%d", calls, lastUpdated)
	}
}
