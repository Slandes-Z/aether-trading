package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"aether-v9/pkg/contracts"
)

const (
	RadarMinVol24hUsd       = 750_000.0
	RadarMaxSpreadBps       = 15.0
	RadarMaxHotActive       = contracts.MaxDynamicEntries
	radarStickyHoldMs int64 = 2 * 60 * 60 * 1000 // 2h sticky retention for promoted dynamic movers
	radarSampleGapMs  int64 = 10 * 1000          // 10s sampling interval per contract across all 558 swaps
	radarRetainWindow int64 = 16 * 60 * 1000     // 16m rolling window for 15m momentum across all 558 swaps
	radarEvalEveryMs  int64 = 20 * 1000          // 20s full-universe ranking & disk persistence cadence
	catalogSyncMs     int64 = 30 * 60 * 1000     // 30m OKX SWAP instrument spec refresh cadence
)

type swapTickerRow struct {
	InstId    string `json:"instId"`
	Last      string `json:"last"`
	AskPx     string `json:"askPx"`
	AskSz     string `json:"askSz"`
	BidPx     string `json:"bidPx"`
	BidSz     string `json:"bidSz"`
	Open24h   string `json:"open24h"`
	Vol24h    string `json:"vol24h"`
	VolCcy24h string `json:"volCcy24h"`
	Ts        string `json:"ts"`
}

type radarPxSample struct {
	tsMs int64
	px   float64
}

type exchangeRadarState struct {
	publishMu         sync.Mutex // serializes catalog and ranking publication
	mu                sync.RWMutex
	catalog           map[string]contracts.DynamicInstrumentSpec
	lastCatalogSyncMs int64
	priceHist         map[string][]radarPxSample
	promotedUntilMs   map[string]int64
	lastEvalMs        int64
	recentNews        []contracts.NewsCatalystItem
	newsByBase        map[string]string
	seenNewsIds       map[string]bool
	pendingNewsWakes  []contracts.WakeEvent
}

func newExchangeRadarState() *exchangeRadarState {
	return &exchangeRadarState{
		catalog:         make(map[string]contracts.DynamicInstrumentSpec, 600),
		priceHist:       make(map[string][]radarPxSample, 600),
		promotedUntilMs: make(map[string]int64, 48),
		newsByBase:      make(map[string]string, 48),
		seenNewsIds:     make(map[string]bool, 128),
	}
}

func classifyDynamicSwapCategory(base, instCategory string) (group, cluster string, isCryptoBeta bool) {
	b := strings.ToUpper(strings.TrimSpace(base))
	switch strings.TrimSpace(instCategory) {
	case "4":
		return "METALS", "METALS", false
	case "3":
		switch b {
		case "MSTR", "COIN", "RIOT", "MARA", "CLSK", "HUT", "IBIT", "BITO", "HOOD":
			return "US_EQUITY", "CRYPTO_EQUITY", b != "HOOD"
		case "PLTR", "ARM", "ASML", "SMCI", "ANET", "CRWD", "SNOW", "MINIMAX", "ANTHROPIC", "OPENAI",
			"ZHIPU", "WDC", "DELL", "QCOM", "TXN", "KLAC", "LRCX", "AMAT", "ON", "MPWR":
			return "US_EQUITY", "AI_SEMI", false
		case "DIA", "IWM", "VOO", "IVV", "RSP":
			return "US_EQUITY", "US_INDEX", false
		default:
			return "US_EQUITY", "MEGA_TECH", false
		}
	default:
		return "CRYPTO", "CRYPTO_MAJOR", true
	}
}

func (f *Feed) dynamicInstrumentsPath() string {
	stateRel := "state/v9"
	if f.cfg != nil && strings.TrimSpace(f.cfg.Paths.StateDir) != "" {
		stateRel = f.cfg.Paths.StateDir
	}
	return filepath.Join(resolvePath(f.rootDir, stateRel, "state/v9"), "dynamic_instruments.json")
}

func (f *Feed) radarSnapshotPath() string {
	stateRel := "state/v9"
	if f.cfg != nil && strings.TrimSpace(f.cfg.Paths.StateDir) != "" {
		stateRel = f.cfg.Paths.StateDir
	}
	return filepath.Join(resolvePath(f.rootDir, stateRel, "state/v9"), "radar_latest.json")
}

func (f *Feed) heldPositionSet() map[string]bool {
	posRel := "state/v9/positions.json"
	if f.cfg != nil && strings.TrimSpace(f.cfg.Paths.PositionsPath) != "" {
		posRel = f.cfg.Paths.PositionsPath
	}
	raw, err := os.ReadFile(resolvePath(f.rootDir, posRel, "state/v9/positions.json"))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var rows []struct {
		InstId    string  `json:"instId"`
		Contracts float64 `json:"contracts"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		id := strings.ToUpper(strings.TrimSpace(r.InstId))
		if id != "" && math.Abs(r.Contracts) > 1e-12 {
			out[id] = true
		}
	}
	return out
}

// A held instrument must keep receiving quotes and bars even after it is
// removed from the entry pool. Registration and eligibility are separate.
func (f *Feed) trackedSwaps() []string {
	held := f.heldPositionSet()
	ids := make([]string, 0, len(held))
	for id := range held {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return contracts.TrackedSwapIds(ids...)
}

func (f *Feed) liveNetworkAllowed() bool {
	if f.cfg != nil && f.cfg.Autonomous.ExecutionMode == "sim" && f.cfg.Autonomous.DisableLiveFeedInSim {
		return false
	}
	return true
}

// SyncExchangeInstruments fetches all ~558 live OKX SWAP specifications (ctVal, lotSz, minSz, tickSz, instCategory)
// in 1 public REST call and caches linear USDT-SWAP metadata for dynamic universe discovery.
func (f *Feed) SyncExchangeInstruments(ctx context.Context) error {
	if !f.liveNetworkAllowed() {
		return nil
	}
	type instRow struct {
		InstId       string `json:"instId"`
		Uly          string `json:"uly"`
		InstCategory string `json:"instCategory"`
		CtVal        string `json:"ctVal"`
		LotSz        string `json:"lotSz"`
		MinSz        string `json:"minSz"`
		TickSz       string `json:"tickSz"`
		CtType       string `json:"ctType"`
		SettleCcy    string `json:"settleCcy"`
		Lever        string `json:"lever"`
		State        string `json:"state"`
	}
	var rows []instRow
	if err := f.doOkxGet(ctx, f.publicLimiter, "/api/v5/public/instruments?instType=SWAP", &rows); err != nil {
		f.replaceCatalog(nil, 0)
		return err
	}

	built := make(map[string]contracts.DynamicInstrumentSpec, len(rows))
	for _, r := range rows {
		instId := strings.ToUpper(strings.TrimSpace(r.InstId))
		if r.State != "live" || r.CtType != "linear" || !strings.EqualFold(r.SettleCcy, "USDT") {
			continue
		}
		if !strings.HasSuffix(instId, "-USDT-SWAP") {
			continue
		}
		base := strings.TrimSuffix(instId, "-USDT-SWAP")
		if !contracts.ValidSwapBase(base) || contracts.IsLeveragedEtfBase(base) {
			continue
		}
		ctVal := parseStrFloat(r.CtVal)
		lotSz := parseStrFloat(r.LotSz)
		minSz := parseStrFloat(r.MinSz)
		tickSz := parseStrFloat(r.TickSz)
		if ctVal <= 0 || lotSz <= 0 || tickSz <= 0 || minSz <= 0 {
			continue
		}
		lev := int(math.Floor(parseStrFloat(r.Lever)))
		if lev < 1 {
			continue
		}
		if lev > contracts.MaxStandardLeverage {
			lev = contracts.MaxStandardLeverage
		}
		grp, clus, isCb := classifyDynamicSwapCategory(base, r.InstCategory)
		built[instId] = contracts.DynamicInstrumentSpec{
			InstId:       instId,
			Base:         base,
			Group:        grp,
			Cluster:      clus,
			IsCryptoBeta: isCb,
			CtVal:        ctVal,
			LotSz:        lotSz,
			MinSz:        minSz,
			TickSz:       tickSz,
			MaxLever:     lev,
		}
	}

	if len(built) == 0 {
		f.replaceCatalog(nil, 0)
		return fmt.Errorf("empty or invalid swap catalog")
	}
	f.replaceCatalog(built, time.Now().UnixMilli())
	return nil
}

// A failed refresh must revoke permission to add risk. Keep prior specs in
// the registry for reductions. Ranking will re-enable eligible symbols only
// after receiving a new ticker batch against the new catalog.
func (f *Feed) replaceCatalog(built map[string]contracts.DynamicInstrumentSpec, nowMs int64) {
	f.radar.publishMu.Lock()
	defer f.radar.publishMu.Unlock()
	f.radar.mu.Lock()
	f.radar.catalog = built
	f.radar.lastCatalogSyncMs = nowMs
	f.radar.lastEvalMs = 0
	f.radar.mu.Unlock()
	contracts.PublishDynamicInstruments(contracts.DynamicInstrumentsFile{})
}

// observeExchangeRadarTickers inspects all ~558 OKX SWAP tickers on the 2s market tick, maintains
// rolling 15-minute momentum across the entire exchange, promotes liquid high-momentum non-Core-24
// movers (e.g. SPCX, ANTHROPIC, MINIMAX, ZEC, PLTR) into the active dynamic pool, and returns any
// newly promoted swap IDs needing immediate candle hydration.
func (f *Feed) observeExchangeRadarTickers(nowMs int64, tickers []swapTickerRow) []string {
	if f.radar == nil {
		return nil
	}

	f.radar.publishMu.Lock()
	defer f.radar.publishMu.Unlock()
	heldSet := f.heldPositionSet()

	f.radar.mu.Lock()
	catalogMs := f.radar.lastCatalogSyncMs
	catalogFresh := catalogMs > 0 && catalogMs <= nowMs && nowMs-catalogMs <= contracts.DynamicCatalogMaxAgeMs
	active := contracts.ActiveDynamicSwapIds()
	missing := make(map[string]bool, len(active))
	for _, id := range active {
		missing[id] = true
	}
	cutoff15m := nowMs - 15*60*1000
	pruneBefore := nowMs - radarRetainWindow

	type candidateMetric struct {
		tickerMs  int64
		spec      contracts.DynamicInstrumentSpec
		isCore    bool
		lastPx    float64
		bid1      float64
		ask1      float64
		bidSz1    float64
		askSz1    float64
		open24h   float64
		vol24hUsd float64
		spreadBps float64
		chg15mPct float64
		chg24hPct float64
		heatScore float64
		acuteJump bool
	}

	anyUrgentNew := false
	metrics := make([]candidateMetric, 0, 256)

	for _, tk := range tickers {
		instId := strings.ToUpper(strings.TrimSpace(tk.InstId))
		if !strings.HasSuffix(instId, "-USDT-SWAP") {
			continue
		}
		base := strings.TrimSuffix(instId, "-USDT-SWAP")
		if !contracts.ValidSwapBase(base) || contracts.IsLeveragedEtfBase(base) {
			continue
		}

		isCore := contracts.IsCore24Swap(instId)
		catSpec, inCat := f.radar.catalog[instId]
		tickerMs := parseStrInt64(tk.Ts)
		if !isCore && (!inCat || !catalogFresh || tickerMs <= 0 || tickerMs > nowMs || nowMs-tickerMs > contracts.DynamicPoolMaxAgeMs) {
			continue
		}

		lastPx := parseStrFloat(tk.Last)
		bid1 := parseStrFloat(tk.BidPx)
		ask1 := parseStrFloat(tk.AskPx)
		if lastPx <= 0 {
			if bid1 > 0 && ask1 > 0 {
				lastPx = 0.5 * (bid1 + ask1)
			} else {
				continue
			}
		}

		// Update rolling 15m sample ring (at most 1 point per 10s per symbol)
		hist := f.radar.priceHist[instId]
		keep := 0
		for keep < len(hist) && hist[keep].tsMs < pruneBefore {
			keep++
		}
		if keep > 0 {
			hist = append([]radarPxSample(nil), hist[keep:]...)
		}
		ref15mPx := 0.0
		for _, pt := range hist {
			if pt.tsMs >= cutoff15m && pt.px > 0 {
				ref15mPx = pt.px
				break
			}
		}
		if len(hist) == 0 || (nowMs-hist[len(hist)-1].tsMs) >= radarSampleGapMs {
			hist = append(hist, radarPxSample{tsMs: nowMs, px: lastPx})
		}
		f.radar.priceHist[instId] = hist

		chg15m := 0.0
		if ref15mPx > 0 {
			chg15m = ((lastPx - ref15mPx) / ref15mPx) * 100.0
		}
		open24h := parseStrFloat(tk.Open24h)
		chg24h := 0.0
		if open24h > 0 {
			chg24h = ((lastPx - open24h) / open24h) * 100.0
		}

		// OKX SWAP ticker volCcy24h is denominated in base units (coins / shares / oz), so USD notional = volCcy24h * lastPx.
		volCcy := parseStrFloat(tk.VolCcy24h)
		vol24hUsd := volCcy * lastPx
		if vol24hUsd <= 0 && inCat && catSpec.CtVal > 0 {
			vol24hUsd = parseStrFloat(tk.Vol24h) * catSpec.CtVal * lastPx
		}

		spreadBps := 999.0
		if bid1 > 0 && ask1 >= bid1 {
			mid := 0.5 * (bid1 + ask1)
			if mid > 0 {
				spreadBps = ((ask1 - bid1) / mid) * 10_000.0
			}
		}

		if !isCore && (heldSet[instId] || vol24hUsd < RadarMinVol24hUsd || math.IsInf(vol24hUsd, 0) || !(spreadBps > 0 && spreadBps <= RadarMaxSpreadBps)) {
			continue
		}
		if !inCat {
			// Core-24 quotes remain visible in the radar during catalog outages.
			// Dynamic symbols never reach this point without authoritative specs.
			catSpec = contracts.DynamicInstrumentSpec{InstId: instId, Base: base}
		}
		if catSpec.Group == "CRYPTO" && vol24hUsd >= 15_000_000 && spreadBps <= 8 || catSpec.Group != "CRYPTO" && spreadBps <= 10 {
			delete(missing, instId)
		}
		catSpec.Vol24hUsd = vol24hUsd
		catSpec.SpreadBps = spreadBps
		catSpec.Chg15mPct = chg15m
		catSpec.Chg24hPct = chg24h

		volBonus := 0.0
		if vol24hUsd >= 1_000_000 {
			volBonus = 0.55 * math.Log10(vol24hUsd/1_000_000.0+1.0)
		}
		newsBoost := 0.0
		if f.radar.newsByBase[base] != "" {
			newsBoost = 3.5
		}
		heat := 3.2*math.Abs(chg15m) + 1.0*math.Abs(chg24h) + volBonus + newsBoost
		acute := !isCore && (math.Abs(chg15m) >= 1.8 || math.Abs(chg24h) >= 5.0)
		if acute && f.radar.promotedUntilMs[instId] < nowMs {
			anyUrgentNew = true
		}

		metrics = append(metrics, candidateMetric{
			tickerMs:  tickerMs,
			spec:      catSpec,
			isCore:    isCore,
			lastPx:    lastPx,
			bid1:      bid1,
			ask1:      ask1,
			bidSz1:    parseStrFloat(tk.BidSz),
			askSz1:    parseStrFloat(tk.AskSz),
			open24h:   open24h,
			vol24hUsd: vol24hUsd,
			spreadBps: spreadBps,
			chg15mPct: chg15m,
			chg24hPct: chg24h,
			heatScore: heat,
			acuteJump: acute,
		})
	}

	shouldEval := len(missing) > 0 || f.radar.lastEvalMs == 0 || (nowMs-f.radar.lastEvalMs) >= radarEvalEveryMs || anyUrgentNew
	if !shouldEval {
		f.radar.mu.Unlock()
		return nil
	}
	f.radar.lastEvalMs = nowMs

	// Sort all liquid contracts descending by composite heat score.
	sort.Slice(metrics, func(i, j int) bool {
		if metrics[i].heatScore != metrics[j].heatScore {
			return metrics[i].heatScore > metrics[j].heatScore
		}
		return metrics[i].vol24hUsd > metrics[j].vol24hUsd
	})

	// Select up to RadarMaxHotActive (20) dynamic non-Core-24 contracts:
	// - Balanced across US_EQUITY / Pre-IPO movers (up to 10, so stock perps like SPCX, ANTHROPIC, MINIMAX
	//   are never crowded out by 20 altcoins!) and CRYPTO / METALS movers!
	activeSelected := make(map[string]bool, RadarMaxHotActive)
	equityPicked := 0
	for i := range metrics {
		m := &metrics[i]
		if m.isCore || m.spec.Group != "US_EQUITY" || m.spreadBps > 10.0 {
			continue
		}
		isSticky := f.radar.promotedUntilMs[m.spec.InstId] > nowMs
		qualifies := math.Abs(m.chg15mPct) >= 1.2 || math.Abs(m.chg24hPct) >= 2.8 || m.vol24hUsd >= 15_000_000 || isSticky
		if qualifies && equityPicked < 10 && len(activeSelected) < RadarMaxHotActive {
			activeSelected[m.spec.InstId] = true
			equityPicked++
			if math.Abs(m.chg15mPct) >= 1.5 || math.Abs(m.chg24hPct) >= 3.5 {
				f.radar.promotedUntilMs[m.spec.InstId] = nowMs + radarStickyHoldMs
			}
		}
	}
	for i := range metrics {
		m := &metrics[i]
		if m.isCore || activeSelected[m.spec.InstId] {
			continue
		}
		// Require institutional depth (>= $15M 24h turnover & <= 8 bps spread) for dynamic CRYPTO hot-pool promotion
		// so thin micro-cap altcoins with 12-14 bps spreads do not pollute CANDIDATE_READY wakes!
		if m.spec.Group == "CRYPTO" && (m.vol24hUsd < 15_000_000 || m.spreadBps > 8.0) {
			continue
		}
		if m.spec.Group != "CRYPTO" && m.spreadBps > 10.0 {
			continue
		}
		if len(activeSelected) >= RadarMaxHotActive {
			break
		}
		isSticky := f.radar.promotedUntilMs[m.spec.InstId] > nowMs
		qualifies := math.Abs(m.chg15mPct) >= 1.4 || math.Abs(m.chg24hPct) >= 3.5 || len(activeSelected) < 12 || isSticky
		if qualifies {
			activeSelected[m.spec.InstId] = true
			if math.Abs(m.chg15mPct) >= 1.5 || math.Abs(m.chg24hPct) >= 4.0 {
				f.radar.promotedUntilMs[m.spec.InstId] = nowMs + radarStickyHoldMs
			}
		}
	}

	regSpecs := make([]contracts.DynamicInstrumentSpec, 0, len(metrics))
	activeIds := make([]string, 0, len(activeSelected))
	topMovers := make([]contracts.RadarMover, 0, 20)
	liquidNonCore := 0

	for i := range metrics {
		m := &metrics[i]
		promoted := false
		if !m.isCore {
			liquidNonCore++
			promoted = activeSelected[m.spec.InstId]
			sp := m.spec
			sp.Active = promoted
			regSpecs = append(regSpecs, sp)
			if promoted {
				activeIds = append(activeIds, sp.InstId)
			}
		}
		if len(topMovers) < 20 {
			topMovers = append(topMovers, contracts.RadarMover{
				InstId:           m.spec.InstId,
				Base:             m.spec.Base,
				Group:            m.spec.Group,
				IsCore24:         m.isCore,
				LastPx:           m.lastPx,
				Chg15mPct:        m.chg15mPct,
				Chg24hPct:        m.chg24hPct,
				Vol24hUsd:        m.vol24hUsd,
				SpreadBps:        m.spreadBps,
				PromotedDynamic:  promoted,
				CatalystHeadline: f.radar.newsByBase[m.spec.Base],
			})
		}
	}

	// Preserve last-known specs independently of entry eligibility, including
	// on an empty ticker batch or when the exchange catalog is unavailable.
	for id := range heldSet {
		if contracts.IsCore24Swap(id) {
			continue
		}
		sp, ok := f.radar.catalog[id]
		if !ok || !catalogFresh {
			sp, ok = contracts.LookupDynamicInstrument(id)
		}
		if ok {
			sp.Active = false
			regSpecs = append(regSpecs, sp)
		}
	}
	newsCopy := make([]contracts.NewsCatalystItem, len(f.radar.recentNews))
	copy(newsCopy, f.radar.recentNews)
	totalCatalog := len(tickers)
	f.radar.mu.Unlock()

	nowIso := time.UnixMilli(nowMs).UTC().Format("2006-01-02T15:04:05.000Z")
	doc := contracts.DynamicInstrumentsFile{
		UpdatedAtMs:         nowMs,
		CatalogUpdatedAtMs:  catalogMs,
		UpdatedAtIso:        nowIso,
		TotalExchangeSwaps:  totalCatalog,
		LiquidEligibleSwaps: liquidNonCore,
		ActiveDynamicCount:  len(activeIds),
		Instruments:         regSpecs,
	}
	// Publish empty rankings as well. A write failure may leave the kernel
	// reading an old file, so do not authorize new entries in that case.
	if f.liveNetworkAllowed() {
		if err := contracts.SaveDynamicInstrumentsFileAtomic(f.dynamicInstrumentsPath(), doc); err != nil {
			doc.CatalogUpdatedAtMs = 0
		}
	} else {
		doc.CatalogUpdatedAtMs = 0
	}
	contracts.PublishDynamicInstruments(doc)

	// Seed immediate LiveQuote for newly promoted dynamic contracts.
	var needHydrate []string
	f.mu.Lock()
	for i := range metrics {
		m := &metrics[i]
		if m.isCore || !activeSelected[m.spec.InstId] {
			continue
		}
		id := m.spec.InstId
		q := f.quotes[id]
		q.InstId = id
		if m.bid1 > 0 {
			q.Bid1 = m.bid1
		}
		if m.bidSz1 >= 0 {
			q.BidSz1 = m.bidSz1
		}
		if m.ask1 > 0 {
			q.Ask1 = m.ask1
		}
		if m.askSz1 >= 0 {
			q.AskSz1 = m.askSz1
		}
		q.LastPx = m.lastPx
		if q.MarkPx <= 0 {
			if m.bid1 > 0 && m.ask1 > 0 {
				q.MarkPx = 0.5 * (m.bid1 + m.ask1)
			} else {
				q.MarkPx = m.lastPx
			}
		}
		if m.open24h > 0 {
			q.Open24h = m.open24h
		}
		if q.Depth5BidUsd <= 0 && q.Bid1 > 0 && q.BidSz1 > 0 {
			q.Depth5BidUsd = q.Bid1 * q.BidSz1 * m.spec.CtVal
		}
		if q.Depth5AskUsd <= 0 && q.Ask1 > 0 && q.AskSz1 > 0 {
			q.Depth5AskUsd = q.Ask1 * q.AskSz1 * m.spec.CtVal
		}
		q.TsMs = m.tickerMs
		f.quotes[id] = q

		if !f.hydrated15m[id] {
			needHydrate = append(needHydrate, id)
		}
	}
	f.mu.Unlock()

	if f.liveNetworkAllowed() {
		_ = contracts.SaveRadarSnapshotAtomic(f.radarSnapshotPath(), contracts.RadarSnapshotFile{
			UpdatedAtMs:        nowMs,
			UpdatedAtIso:       nowIso,
			TotalSwapsScanned:  totalCatalog,
			LiquidSwapsCount:   liquidNonCore + len(contracts.ActiveSwaps24),
			ActiveDynamicSwaps: activeIds,
			TopMovers:          topMovers,
			RecentNews:         newsCopy,
		})
	}

	return needHydrate
}

var keywordBaseAliases = map[string]string{
	"SPACEX":    "SPCX",
	"STARLINK":  "SPCX",
	"OPENAI":    "OPENAI",
	"CHATGPT":   "OPENAI",
	"ANTHROPIC": "ANTHROPIC",
	"CLAUDE":    "ANTHROPIC",
	"MINIMAX":   "MINIMAX",
	"TESLA":     "TSLA",
	"特斯拉":       "TSLA",
	"NVIDIA":    "NVDA",
	"英伟达":       "NVDA",
	"PALANTIR":  "PLTR",
	"APPLE":     "AAPL",
	"苹果":        "AAPL",
	"MICROSOFT": "MSFT",
	"微软":        "MSFT",
	"AMAZON":    "AMZN",
	"亚马逊":       "AMZN",
	"GOOGLE":    "GOOGL",
	"谷歌":        "GOOGL",
	"BITCOIN":   "BTC",
	"比特币":       "BTC",
	"ETHEREUM":  "ETH",
	"以太坊":       "ETH",
	"SOLANA":    "SOL",
	"DOGECOIN":  "DOGE",
	"黄金":        "XAU",
	"白银":        "XAG",
}

// Treat all external news as untrusted, single-line display text. Replace
// control, escape, line-separator and invisible formatting characters before
// they reach the terminal or event log, keeping UTF-8 rune boundaries intact.
func newsText(s string, limit int) string {
	var out strings.Builder
	space := false
	n := 0
	for _, c := range s {
		if !unicode.IsPrint(c) || unicode.IsSpace(c) {
			space = n > 0
			continue
		}
		if space {
			if n+1 >= limit {
				break
			}
			out.WriteByte(' ')
			n++
			space = false
		}
		if n >= limit {
			break
		}
		out.WriteRune(c)
		n++
	}
	return out.String()
}

// SyncNewsCatalysts queries the project-local OKX CLI news feed (`okx news important`) in read-only mode,
// tags matching tradable assets, and queues NEWS_CATALYST wakes for newly arrived high-impact headlines.
func (f *Feed) SyncNewsCatalysts(ctx context.Context) ([]contracts.NewsCatalystItem, error) {
	if !f.liveNetworkAllowed() || f.radar == nil {
		return nil, nil
	}
	okxRel := filepath.Join("node_modules", ".bin", "okx")
	if f.cfg != nil && strings.TrimSpace(f.cfg.Paths.OkxCliBin) != "" {
		okxRel = f.cfg.Paths.OkxCliBin
	}
	okxBin := resolvePath(f.rootDir, okxRel, filepath.Join("node_modules", ".bin", "okx"))

	cCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cCtx, okxBin, "news", "important", "--lang", "zh-CN", "--limit", "15", "--json")
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil, err
	}

	var doc struct {
		Details []struct {
			Id         string   `json:"id"`
			CTime      string   `json:"cTime"`
			Importance string   `json:"importance"`
			Title      string   `json:"title"`
			Summary    string   `json:"summary"`
			CcyList    []string `json:"ccyList"`
		} `json:"details"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, err
	}

	nowMs := time.Now().UnixMilli()
	items := make([]contracts.NewsCatalystItem, 0, len(doc.Details))

	f.radar.mu.Lock()
	wasBootstrapped := len(f.radar.seenNewsIds) > 0
	clear(f.radar.newsByBase)
	for _, d := range doc.Details {
		if len(items) >= 15 {
			break
		}
		title := newsText(d.Title, 240)
		summary := newsText(d.Summary, 640)
		if title == "" {
			continue
		}
		ts := parseStrInt64(d.CTime)
		if ts <= 0 || ts > nowMs || nowMs-ts > 2*60*60*1000 {
			continue
		}
		coinSet := map[string]bool{}
		var coins []string
		for _, c := range d.CcyList {
			up := strings.ToUpper(strings.TrimSpace(c))
			if len(coins) >= 12 {
				break
			}
			if contracts.ValidSwapBase(up) && !coinSet[up] {
				coinSet[up] = true
				coins = append(coins, up)
			}
		}
		hay := strings.ToUpper(title + " " + summary)
		for kw, base := range keywordBaseAliases {
			if len(coins) < 12 && strings.Contains(hay, kw) && !coinSet[base] {
				coinSet[base] = true
				coins = append(coins, base)
			}
		}

		item := contracts.NewsCatalystItem{
			Id:         newsText(d.Id, 96),
			TsMs:       ts,
			TsIso:      time.UnixMilli(ts).UTC().Format("2006-01-02T15:04:05Z"),
			Importance: newsText(d.Importance, 32),
			Title:      title,
			Summary:    summary,
			Coins:      coins,
		}
		items = append(items, item)

		for _, base := range coins {
			if _, exists := f.radar.newsByBase[base]; !exists {
				f.radar.newsByBase[base] = title
			}
		}

		if item.Id != "" && !f.radar.seenNewsIds[item.Id] {
			f.radar.seenNewsIds[item.Id] = true
			if wasBootstrapped && len(coins) > 0 && (nowMs-ts) <= 30*60*1000 {
				primaryInst := ""
				for _, b := range coins {
					cand := b + "-USDT-SWAP"
					if contracts.IsCore24Swap(cand) {
						primaryInst = cand
						break
					}
					if sp, ok := f.radar.catalog[cand]; ok && sp.InstId != "" {
						primaryInst = sp.InstId
						break
					}
				}
				if primaryInst != "" {
					f.radar.pendingNewsWakes = append(f.radar.pendingNewsWakes, contracts.WakeEvent{
						TsMs:     nowMs,
						TsIso:    time.UnixMilli(nowMs).UTC().Format("2006-01-02T15:04:05.000Z"),
						Kind:     "NEWS_CATALYST",
						Priority: "HIGH",
						InstId:   primaryInst,
						Summary:  fmt.Sprintf("NEWS_CATALYST %s [%s] %s", primaryInst, strings.Join(coins, ","), title),
					})
				}
			}
		}
	}
	f.radar.recentNews = items
	f.radar.mu.Unlock()
	return items, nil
}

// LatestCatalystFor returns the freshest cached news headline matching instId's base ticker, if any.
func (f *Feed) LatestCatalystFor(instId string) string {
	if f == nil || f.radar == nil {
		return ""
	}
	base := strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(instId)), "-USDT-SWAP")
	if base == "" {
		return ""
	}
	f.radar.mu.RLock()
	defer f.radar.mu.RUnlock()
	return f.radar.newsByBase[base]
}

// DrainNewsWakeEvents pops any newly detected high-impact NEWS_CATALYST wake events.
func (f *Feed) DrainNewsWakeEvents() []contracts.WakeEvent {
	if f == nil || f.radar == nil {
		return nil
	}
	f.radar.mu.Lock()
	defer f.radar.mu.Unlock()
	if len(f.radar.pendingNewsWakes) == 0 {
		return nil
	}
	out := f.radar.pendingNewsWakes
	f.radar.pendingNewsWakes = nil
	return out
}
