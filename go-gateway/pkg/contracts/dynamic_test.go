package contracts

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDynamicEntryRequiresFreshCatalogAndPool(t *testing.T) {
	ResetDynamicInstrumentsForTest()
	t.Cleanup(ResetDynamicInstrumentsForTest)
	const now = int64(1_800_000_000_000)
	const id = "SYNTEST-USDT-SWAP"
	sp := DynamicInstrumentSpec{InstId: id, Base: "SYNTEST", Group: "CRYPTO", Cluster: "CRYPTO_MAJOR", IsCryptoBeta: true, CtVal: 2, LotSz: 1, MinSz: 1, TickSz: 0.00000001, MaxLever: 5, Vol24hUsd: 50_000_000, SpreadBps: 2, Active: true}
	doc := DynamicInstrumentsFile{UpdatedAtMs: now, CatalogUpdatedAtMs: now, Instruments: []DynamicInstrumentSpec{sp}}
	SetDynamicEntriesEnabled(true)
	path := filepath.Join(t.TempDir(), "dynamic_instruments.json")
	if err := SaveDynamicInstrumentsFileAtomic(path, doc); err != nil {
		t.Fatal(err)
	}
	if LoadDynamicInstrumentsFile(path) != 1 || DynamicEntryAllowed(id, now) {
		t.Fatal("disk alone must only grant observation")
	}
	if PublishDynamicInstruments(doc) != 1 || !DynamicEntryAllowed(id, now) {
		t.Fatal("computed fresh pool rejected")
	}
	if DynamicEntryAllowed(id, now-1) || DynamicEntryAllowed(id, now+DynamicPoolMaxAgeMs+1) {
		t.Fatal("future or expired pool accepted")
	}
	doc.CatalogUpdatedAtMs = now - DynamicCatalogMaxAgeMs - 1
	PublishDynamicInstruments(doc)
	if DynamicEntryAllowed(id, now) {
		t.Fatal("expired catalog refreshed by new ticker")
	}
	doc.CatalogUpdatedAtMs = now
	PublishDynamicInstruments(doc)
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	LoadDynamicInstrumentsFile(path)
	if DynamicEntryAllowed(id, now) || len(ActiveDynamicSwapIds()) != 0 {
		t.Fatal("bad snapshot did not revoke active pool")
	}
	if spec, ok := LookupDynamicInstrument(id); !ok || spec.Active || spec.CtVal != sp.CtVal {
		t.Fatal("missing last known contract spec for exits")
	}
	for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		doc.Instruments[0].TickSz = bad
		if PublishDynamicInstruments(doc) != 0 || DynamicEntryAllowed(id, now) {
			t.Fatal("invalid price step accepted")
		}
	}
}

func TestDynamicBaseCannotEscapeCacheOrSpoofCore(t *testing.T) {
	ResetDynamicInstrumentsForTest()
	t.Cleanup(ResetDynamicInstrumentsForTest)
	for _, base := range []string{"../BAD", "a/b", "..\\BAD", "%2f", "A B", "X\x1b", "X\n", "X\u202eY", "-SYMBOL"} {
		if ValidSwapBase(base) {
			t.Errorf("accepted %q", base)
		}
	}
	if !ValidSwapBase("COIN_2") || !ValidSwapBase("测试") {
		t.Fatal("valid base rejected")
	}
	sp := DynamicInstrumentSpec{InstId: "SYNTEST-USDT-SWAP", Base: "BTC", CtVal: 1, LotSz: 1, MinSz: 1, TickSz: 1, MaxLever: 1}
	if RegisterDynamicInstruments([]DynamicInstrumentSpec{sp}, true) != 0 {
		t.Fatal("registered mismatched base")
	}
}
