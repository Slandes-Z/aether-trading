package market

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"aether-v9/pkg/contracts"
)

// All requests are handled in memory. No API, profile, or exchange is involved.
type catalogFixture string

func (s catalogFixture) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(s)))}, nil
}

func TestRadarRequiresRealCatalogAndClearsRetiredEntries(t *testing.T) {
	contracts.ResetDynamicInstrumentsForTest()
	t.Cleanup(contracts.ResetDynamicInstrumentsForTest)
	contracts.SetDynamicEntriesEnabled(true)
	f := NewFeed(t.TempDir(), nil)
	const id = "SYNTEST-USDT-SWAP"
	const catalog = `{"code":"0","data":[{"instId":"SYNTEST-USDT-SWAP","state":"live","ctType":"linear","settleCcy":"USDT","instCategory":"1","ctVal":"2","lotSz":"1","minSz":"1","tickSz":"0.001","lever":"10"}]}`
	observe := func(ms int64) {
		f.observeExchangeRadarTickers(ms, []swapTickerRow{{InstId: id, Last: "100", BidPx: "99.99", AskPx: "100.01", Open24h: "80", VolCcy24h: "500000", Ts: strconv.FormatInt(ms, 10)}})
	}
	checkPool := func(ms int64, allowed bool) {
		t.Helper()
		if contracts.DynamicEntryAllowed(id, ms) != allowed {
			t.Fatalf("entry status should be %t", allowed)
		}
		var doc contracts.DynamicInstrumentsFile
		data, err := os.ReadFile(f.dynamicInstrumentsPath())
		if err != nil || json.Unmarshal(data, &doc) != nil {
			t.Fatalf("invalid file: %v", err)
		}
		if (doc.ActiveDynamicCount == 1) != allowed {
			t.Errorf("persisted unexpected count %d", doc.ActiveDynamicCount)
		}
	}
	observe(time.Now().UnixMilli())
	if _, ok := contracts.LookupDynamicInstrument(id); ok {
		t.Fatal("fabricated a spec from tickers alone")
	}
	warm := func() int64 {
		t.Helper()
		f.httpClient.Transport = catalogFixture(catalog)
		if err := f.SyncExchangeInstruments(context.Background()); err != nil {
			t.Fatal(err)
		}
		ms := time.Now().UnixMilli()
		observe(ms)
		checkPool(ms, true)
		return ms
	}
	ms := warm()
	f.observeExchangeRadarTickers(ms+1, nil)
	checkPool(ms+1, false)
	if sp, ok := contracts.LookupDynamicInstrument(id); !ok || sp.Active || sp.CtVal != 2 {
		t.Fatal("empty ticker batch discarded or reactivated the specification")
	}
	ms = warm()
	late := ms + contracts.DynamicCatalogMaxAgeMs + 1
	observe(late)
	checkPool(late, false)
	ms = warm()
	f.httpClient.Transport = catalogFixture(strings.Replace(catalog, `"minSz":"1"`, `"minSz":""`, 1))
	if err := f.SyncExchangeInstruments(context.Background()); err == nil {
		t.Fatal("catalog missing minSz accepted")
	}
	observe(ms + 1)
	checkPool(ms+1, false)
	ms = warm()
	pos := filepath.Join(f.rootDir, "state", "v9", "positions.json")
	if err := os.WriteFile(pos, []byte(`[{"instId":"SYNTEST-USDT-SWAP","contracts":2}]`), 0600); err != nil {
		t.Fatal(err)
	}
	observe(ms + 1)
	checkPool(ms+1, false)
	if !slices.Contains(f.trackedSwaps(), id) {
		t.Fatal("held symbol no longer tracked")
	}
}

func TestRadarSanitizesExternalNewsBeforeCachingOrWake(t *testing.T) {
	dir := t.TempDir()
	var cfg contracts.V9Config
	cfg.Paths.OkxCliBin = filepath.Join(dir, "stub-news")
	f := NewFeed(dir, &cfg)
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	f.radar.seenNewsIds["seed"] = true
	item := map[string]any{"id": "a\nb", "cTime": now, "importance": "x\u202ey", "title": "BTC\r\n\x1b[31m发布\u2028" + strings.Repeat("字", 500), "summary": "a\x00b\u0085\u2029" + strings.Repeat("字", 800), "ccyList": []string{"BTC", "ETH\nBAD", "../BTC", "X\x1b"}}
	raw, err := json.Marshal(map[string]any{"details": []any{item}})
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$1 $2\" = 'news important' ] || exit 64\ncat <<'EOF'\n" + string(raw) + "\nEOF\n"
	if err := os.WriteFile(cfg.Paths.OkxCliBin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	items, err := f.SyncNewsCatalysts(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("unexpected news: %v, %d", err, len(items))
	}
	got := items[0]
	if len([]rune(got.Title)) > 240 || len([]rune(got.Summary)) > 640 || len(got.Coins) != 1 || got.Coins[0] != "BTC" {
		t.Fatal("unbounded or invalid fields")
	}
	wakes := f.DrainNewsWakeEvents()
	if len(wakes) != 1 {
		t.Fatalf("wakes: %d", len(wakes))
	}
	for _, v := range []string{got.Id, got.Importance, got.Title, got.Summary, wakes[0].Summary, f.LatestCatalystFor("BTC-USDT-SWAP")} {
		if v == "" || strings.ContainsAny(v, "\x1b\r\n\x00\u0085\u2028\u2029\u202e") {
			t.Errorf("bad display value %q", v)
		}
	}
}

func TestCandleCacheRejectsUnregisteredPaths(t *testing.T) {
	f := NewFeed(t.TempDir(), nil)
	f.httpClient.Transport = catalogFixture(`{"code":"0","data":[]}`)
	for _, id := range []string{"../BAD-USDT-SWAP", "BAD/TEST-USDT-SWAP", "BTC-USDT-SWAP\n", ""} {
		if _, err := f.SyncIncrementalCandlesForSymbols(context.Background(), []string{id}); err == nil {
			t.Fatalf("invalid ID %q accepted", id)
		}
	}
}
