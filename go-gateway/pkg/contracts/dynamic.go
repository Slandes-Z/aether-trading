package contracts

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

// DynamicInstrumentSpec describes a dynamically discovered linear USDT-SWAP contract on OKX
// beyond the permanent Core-24 WFO anchor universe.
type DynamicInstrumentSpec struct {
	Idx          int     `json:"idx,omitempty"`
	InstId       string  `json:"instId"`
	Base         string  `json:"base"`
	Group        string  `json:"group"`   // CRYPTO | US_EQUITY | METALS
	Cluster      string  `json:"cluster"` // CRYPTO_MAJOR | CRYPTO_EQUITY | AI_SEMI | MEGA_TECH | US_INDEX | METALS
	IsCryptoBeta bool    `json:"isCryptoBeta"`
	CtVal        float64 `json:"ctVal"`
	LotSz        float64 `json:"lotSz"`
	MinSz        float64 `json:"minSz"`
	TickSz       float64 `json:"tickSz"`
	MaxLever     int     `json:"maxLever"`
	Vol24hUsd    float64 `json:"vol24hUsd,omitempty"`
	SpreadBps    float64 `json:"spreadBps,omitempty"`
	Chg15mPct    float64 `json:"chg15mPct,omitempty"`
	Chg24hPct    float64 `json:"chg24hPct,omitempty"`
	Active       bool    `json:"active"`
}

type DynamicInstrumentsFile struct {
	CatalogUpdatedAtMs  int64                   `json:"catalogUpdatedAtMs"`
	UpdatedAtMs         int64                   `json:"updatedAtMs"`
	UpdatedAtIso        string                  `json:"updatedAtIso"`
	TotalExchangeSwaps  int                     `json:"totalExchangeSwaps"`
	LiquidEligibleSwaps int                     `json:"liquidEligibleSwaps"`
	ActiveDynamicCount  int                     `json:"activeDynamicCount"`
	Instruments         []DynamicInstrumentSpec `json:"instruments"`
}

type NewsCatalystItem struct {
	Id         string   `json:"id"`
	TsMs       int64    `json:"tsMs"`
	TsIso      string   `json:"tsIso"`
	Importance string   `json:"importance"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary,omitempty"`
	Coins      []string `json:"coins,omitempty"`
}

type RadarMover struct {
	InstId           string  `json:"instId"`
	Base             string  `json:"base"`
	Group            string  `json:"group"`
	IsCore24         bool    `json:"isCore24"`
	LastPx           float64 `json:"lastPx"`
	Chg15mPct        float64 `json:"chg15mPct"`
	Chg24hPct        float64 `json:"chg24hPct"`
	Vol24hUsd        float64 `json:"vol24hUsd"`
	SpreadBps        float64 `json:"spreadBps"`
	PromotedDynamic  bool    `json:"promotedDynamic"`
	CatalystHeadline string  `json:"catalystHeadline,omitempty"`
}

type RadarSnapshotFile struct {
	UpdatedAtMs        int64              `json:"updatedAtMs"`
	UpdatedAtIso       string             `json:"updatedAtIso"`
	TotalSwapsScanned  int                `json:"totalSwapsScanned"`
	LiquidSwapsCount   int                `json:"liquidSwapsCount"`
	ActiveDynamicSwaps []string           `json:"activeDynamicSwaps"`
	TopMovers          []RadarMover       `json:"topMovers"`
	RecentNews         []NewsCatalystItem `json:"recentNews,omitempty"`
}

var core24Set = func() map[string]bool {
	m := make(map[string]bool, len(ActiveSwaps24))
	for _, id := range ActiveSwaps24 {
		m[id] = true
	}
	return m
}()

// IsCore24Swap reports whether instId is one of the permanent 24 anchor swaps.
func IsCore24Swap(instId string) bool {
	return core24Set[strings.ToUpper(strings.TrimSpace(instId))]
}

// ValidSwapBase also protects path components when deriving bar-cache filenames.
func ValidSwapBase(base string) bool {
	if base == "" || len(base) > 64 {
		return false
	}
	for _, c := range base {
		if c != '_' && !unicode.IsLetter(c) && !unicode.IsNumber(c) {
			return false
		}
	}
	return true
}

// IsLeveragedEtfBase excludes 2x/3x leveraged & inverse ETFs from dynamic admission
// (mirrors rust-core/src/types.rs is_leveraged_etf_base and immutable_floors.mjs excludeLeveragedEtfs).
func IsLeveragedEtfBase(base string) bool {
	b := strings.ToUpper(strings.TrimSpace(base))
	switch b {
	case "TQQQ", "SQQQ", "SOXL", "SOXS", "NVDL", "NVDS", "TSLL", "TSLS",
		"MSTU", "MSTZ", "AMDL", "CONL", "UVXY", "SVXY", "TMF", "TMV",
		"KORU", "LABU", "LABD", "YINN", "YANG", "BOIL", "KOLD",
		"ANDD", "ANUU", "INTW":
		return true
	}
	if strings.HasPrefix(b, "CSOP") &&
		(strings.HasSuffix(b, "2L") || strings.HasSuffix(b, "2S") || strings.HasSuffix(b, "3L") || strings.HasSuffix(b, "3S")) {
		return true
	}
	return false
}

// A ticker refresh cannot extend the lifetime of an obsolete contract catalog.
const (
	DynamicPoolMaxAgeMs    int64 = 90 * 1000
	DynamicCatalogMaxAgeMs int64 = 35 * 60 * 1000
	MaxDynamicEntries            = 20
)

var (
	dynEnabled              bool
	dynPoolMs, dynCatalogMs int64
	dynRegMu                sync.RWMutex
	dynByInst               = map[string]DynamicInstrumentSpec{}
	dynByBase               = map[string]string{}
	dynOrder                []string
	dynActiveList           []string
)

// SetDynamicEntriesEnabled is called at startup. An opt-in never authorizes
// a cached, unverified or expired instrument by itself.
func SetDynamicEntriesEnabled(enabled bool) {
	dynRegMu.Lock()
	defer dynRegMu.Unlock()
	dynEnabled = enabled
}

func DynamicEntryAllowed(instID string, nowMs int64) bool {
	dynRegMu.RLock()
	defer dynRegMu.RUnlock()
	sp, ok := dynByInst[strings.ToUpper(strings.TrimSpace(instID))]
	return dynEnabled && ok && sp.Active && len(dynActiveList) <= MaxDynamicEntries &&
		dynCatalogMs > 0 && dynPoolMs >= dynCatalogMs && nowMs >= dynPoolMs &&
		nowMs-dynPoolMs <= DynamicPoolMaxAgeMs && nowMs-dynCatalogMs <= DynamicCatalogMaxAgeMs &&
		!math.IsInf(sp.Vol24hUsd, 0) && sp.Vol24hUsd >= 750_000 && sp.SpreadBps > 0 && sp.SpreadBps <= 15
}

// ResetDynamicInstrumentsForTest clears the in-memory dynamic swap registry for isolated unit tests.
func ResetDynamicInstrumentsForTest() {
	dynRegMu.Lock()
	defer dynRegMu.Unlock()
	dynByInst = map[string]DynamicInstrumentSpec{}
	dynByBase = map[string]string{}
	dynOrder = nil
	dynActiveList = nil
	dynEnabled = false
	dynPoolMs, dynCatalogMs = 0, 0
}

// PublishDynamicInstruments installs a complete ranking made by this process
// with a public exchange catalog. Neither disk snapshots nor manual registry
// updates are trusted for increasing exposure.
func PublishDynamicInstruments(doc DynamicInstrumentsFile) int {
	dynRegMu.Lock()
	defer dynRegMu.Unlock()
	dynPoolMs, dynCatalogMs = doc.UpdatedAtMs, doc.CatalogUpdatedAtMs
	return registerLocked(doc.Instruments, true)
}

// RegisterDynamicInstruments populates the registry without authorizing trades.
func RegisterDynamicInstruments(specs []DynamicInstrumentSpec, replaceActive bool) int {
	dynRegMu.Lock()
	defer dynRegMu.Unlock()

	dynPoolMs, dynCatalogMs = 0, 0
	return registerLocked(specs, replaceActive)
}

func registerLocked(specs []DynamicInstrumentSpec, replaceActive bool) int {
	if replaceActive {
		// Keep the contract metadata for exit/stop management, but retire all
		// old entry permissions, including symbols absent from this snapshot.
		for _, id := range dynActiveList {
			sp := dynByInst[id]
			sp.Active = false
			dynByInst[id] = sp
		}
		dynActiveList = dynActiveList[:0]
	}
	activeSeen := make(map[string]bool, len(dynActiveList)+len(specs))
	for _, id := range dynActiveList {
		activeSeen[id] = true
	}

	registered := 0
	for _, raw := range specs {
		instId := strings.ToUpper(strings.TrimSpace(raw.InstId))
		if !strings.HasSuffix(instId, "-USDT-SWAP") || core24Set[instId] {
			continue
		}
		base := strings.ToUpper(strings.TrimSpace(raw.Base))
		if base == "" {
			base = strings.TrimSuffix(instId, "-USDT-SWAP")
		}
		if !ValidSwapBase(base) || base+"-USDT-SWAP" != instId || IsLeveragedEtfBase(base) {
			continue
		}
		if !(raw.CtVal > 0 && raw.LotSz > 0 && raw.MinSz > 0 && raw.TickSz > 0) || math.IsInf(raw.CtVal+raw.LotSz+raw.MinSz+raw.TickSz, 0) || raw.MaxLever < 1 {
			continue
		}
		maxLev := raw.MaxLever
		if maxLev > MaxStandardLeverage {
			maxLev = MaxStandardLeverage
		}
		grp := strings.ToUpper(strings.TrimSpace(raw.Group))
		switch grp {
		case "CRYPTO", "US_EQUITY", "METALS":
		default:
			grp = "CRYPTO"
		}
		clus := strings.ToUpper(strings.TrimSpace(raw.Cluster))
		if clus == "" {
			switch grp {
			case "US_EQUITY":
				clus = "MEGA_TECH"
			case "METALS":
				clus = "METALS"
			default:
				clus = "CRYPTO_MAJOR"
			}
		}

		existing, exists := dynByInst[instId]
		idx := existing.Idx
		if !exists {
			if len(dynOrder) >= 1024 {
				continue
			}
			idx = len(ActiveSwaps24) + len(dynOrder)
			dynOrder = append(dynOrder, instId)
		}

		clean := DynamicInstrumentSpec{
			Idx:          idx,
			InstId:       instId,
			Base:         base,
			Group:        grp,
			Cluster:      clus,
			IsCryptoBeta: raw.IsCryptoBeta || grp == "CRYPTO",
			CtVal:        raw.CtVal,
			LotSz:        raw.LotSz,
			MinSz:        raw.MinSz,
			TickSz:       raw.TickSz,
			MaxLever:     maxLev,
			Vol24hUsd:    raw.Vol24hUsd,
			SpreadBps:    raw.SpreadBps,
			Chg15mPct:    raw.Chg15mPct,
			Chg24hPct:    raw.Chg24hPct,
			Active:       raw.Active,
		}
		dynByInst[instId] = clean
		dynByBase[base] = instId
		registered++

		if clean.Active && !activeSeen[instId] {
			activeSeen[instId] = true
			dynActiveList = append(dynActiveList, instId)
		} else if !clean.Active && activeSeen[instId] {
			delete(activeSeen, instId)
			filtered := dynActiveList[:0]
			for _, id := range dynActiveList {
				if id != instId {
					filtered = append(filtered, id)
				}
			}
			dynActiveList = filtered
		}
	}
	return registered
}

// LookupDynamicInstrument resolves a registered non-Core-24 linear USDT-SWAP by InstId or Base symbol.
func LookupDynamicInstrument(instIdOrBase string) (DynamicInstrumentSpec, bool) {
	s := strings.ToUpper(strings.TrimSpace(instIdOrBase))
	if s == "" {
		return DynamicInstrumentSpec{}, false
	}
	dynRegMu.RLock()
	defer dynRegMu.RUnlock()

	if sp, ok := dynByInst[s]; ok {
		return sp, true
	}
	if instId, ok := dynByBase[s]; ok {
		if sp, ok2 := dynByInst[instId]; ok2 {
			return sp, true
		}
	}
	if !strings.HasSuffix(s, "-USDT-SWAP") {
		if sp, ok := dynByInst[s+"-USDT-SWAP"]; ok {
			return sp, true
		}
	}
	return DynamicInstrumentSpec{}, false
}

// ActiveDynamicSwapIds returns the currently promoted hot dynamic swap IDs.
func ActiveDynamicSwapIds() []string {
	dynRegMu.RLock()
	defer dynRegMu.RUnlock()
	out := make([]string, len(dynActiveList))
	copy(out, dynActiveList)
	return out
}

// AllDynamicInstruments returns all registered dynamic specs in stable index order.
func AllDynamicInstruments() []DynamicInstrumentSpec {
	dynRegMu.RLock()
	defer dynRegMu.RUnlock()
	out := make([]DynamicInstrumentSpec, 0, len(dynOrder))
	for _, id := range dynOrder {
		if sp, ok := dynByInst[id]; ok {
			out = append(out, sp)
		}
	}
	return out
}

// TrackedSwapIds returns Core-24 + ActiveDynamicSwapIds + any extra registered open-position swap IDs.
func TrackedSwapIds(extraInstIds ...string) []string {
	dynActive := ActiveDynamicSwapIds()
	seen := make(map[string]bool, len(ActiveSwaps24)+len(dynActive)+len(extraInstIds))
	out := make([]string, 0, len(ActiveSwaps24)+len(dynActive)+len(extraInstIds))
	for _, id := range ActiveSwaps24 {
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range dynActive {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, raw := range extraInstIds {
		id := strings.ToUpper(strings.TrimSpace(raw))
		if id == "" || seen[id] {
			continue
		}
		if sp, ok := LookupDynamicInstrument(id); ok && !seen[sp.InstId] {
			seen[sp.InstId] = true
			out = append(out, sp.InstId)
		}
	}
	return out
}

// LoadDynamicInstrumentsFile bootstraps metadata for observation and exits.
// A disk read never refreshes the process-local entry authorization.
func LoadDynamicInstrumentsFile(path string) int {
	raw, err := os.ReadFile(path)
	var doc DynamicInstrumentsFile
	if err == nil && json.Unmarshal(raw, &doc) != nil {
		doc = DynamicInstrumentsFile{}
		var legacy []DynamicInstrumentSpec
		if json.Unmarshal(raw, &legacy) == nil {
			doc.Instruments = legacy
		}
	}
	dynRegMu.Lock()
	defer dynRegMu.Unlock()
	if len(doc.Instruments) == 0 {
		dynPoolMs, dynCatalogMs = 0, 0
		return registerLocked(nil, true)
	}
	if dynPoolMs > 0 {
		// Only the live feed may modify a live snapshot. It publishes after
		// persisting, so an older in-flight read cannot overwrite new specs.
		return 0
	}
	return registerLocked(doc.Instruments, true)
}

func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dyn.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	_ = tmp.Sync()
	_ = tmp.Close()
	return os.Rename(tmpName, path)
}

func SaveDynamicInstrumentsFileAtomic(path string, doc DynamicInstrumentsFile) error {
	return writeJSONAtomic(path, doc)
}

func SaveRadarSnapshotAtomic(path string, doc RadarSnapshotFile) error {
	return writeJSONAtomic(path, doc)
}
