//! Frozen core contracts, 24-instrument specifications, and Immutable Floor constants for AETHER-V9.

pub const EXPECTED_FLOORS_SHA256: &str = "0556452dab9cab0b6a0e6a2993675950b6a4b5caa1cb4ab6703ce1f9833b2670";
pub const DEFAULT_OKX_PROFILE: &str = "sandbox";

// Four Immutable Anti-Liquidation Floors (mirrors scripts/immutable_floors.mjs byte-for-byte)
pub const MAX_STANDARD_LEVERAGE: u32 = 5;
pub const MIN_LIQ_SAFETY_RATIO: f64 = 2.2;
pub const DEFAULT_MMR_PROXY: f64 = 0.006;
pub const PERP_ROUTINE_CAP_PCT: f64 = 0.030;
pub const PERP_APLUS_CAP_PCT: f64 = 0.045;
pub const MAX_TOTAL_OPEN_RISK_PCT: f64 = 0.120;
pub const MAX_CRYPTO_BETA_SAME_SIDE_PCT: f64 = 0.090;
pub const DD_PRE_BRAKE_PCT: f64 = 0.120;
pub const MAX_DRAWDOWN_HALT_PCT: f64 = 0.200;
pub const MAX_TOTAL_SLOTS: usize = 6;
pub const MAX_CRYPTO_SLOTS: usize = 2;
pub const MAX_US_EQUITY_SLOTS: usize = 4;
pub const MAX_METALS_SLOTS: usize = 2;
pub const MAX_NEW_ORDER_SLIPPAGE_BPS: f64 = 15.0;
pub const MAX_NEW_ORDER_SPREAD_BPS: f64 = 15.0;

// V10 Dual-Layer Risk, Margin, Graded Drawdown & Trade-Frequency Floors
pub const PERP_DEFAULT_RISK_PCT: f64 = 0.020;
pub const MAX_SINGLE_MARGIN_LOSS_PCT: f64 = 0.200;
pub const MAX_TOTAL_MARGIN_PCT: f64 = 0.700;
pub const DD_TIER1_PCT: f64 = 0.080;
pub const DD_TIER2_APLUS_ONLY_PCT: f64 = 0.120;
pub const DD_TIER3_CLOSE_ONLY_PCT: f64 = 0.150;
pub const MIN_TRADES_PER_WEEK: f64 = 5.0;

pub const BAR_MAGIC: &[u8; 8] = b"V9BARS01";
pub const BAR_HEADER_BYTES: usize = 64;
pub const BAR_RECORD_BYTES: usize = 64;

/// Packed 64-byte binary bar record (`V9BARS01`).
#[repr(C)]
#[derive(Debug, Clone, Copy, Default)]
pub struct BarRecord {
    pub ts_ms: i64,
    pub open: f64,
    pub high: f64,
    pub low: f64,
    pub close: f64,
    pub vol: f64,
    pub oi_usd: f64,
    pub funding_rate: f64,
}

/// Cache-friendly Structure-of-Arrays (SoA) columnar bar series for SIMD/vectorized math.
#[derive(Debug, Clone, Default)]
pub struct BarSeries {
    pub period_ms: i64,
    pub ts_ms: Vec<i64>,
    pub open: Vec<f64>,
    pub high: Vec<f64>,
    pub low: Vec<f64>,
    pub close: Vec<f64>,
    pub vol: Vec<f64>,
    pub oi_usd: Vec<f64>,
    pub funding_rate: Vec<f64>,
}

impl BarSeries {
    pub fn len(&self) -> usize {
        self.ts_ms.len()
    }
    pub fn is_empty(&self) -> bool {
        self.ts_ms.is_empty()
    }
    pub fn from_records(period_ms: i64, recs: &[BarRecord]) -> Self {
        let n = recs.len();
        let mut s = Self {
            period_ms,
            ts_ms: Vec::with_capacity(n),
            open: Vec::with_capacity(n),
            high: Vec::with_capacity(n),
            low: Vec::with_capacity(n),
            close: Vec::with_capacity(n),
            vol: Vec::with_capacity(n),
            oi_usd: Vec::with_capacity(n),
            funding_rate: Vec::with_capacity(n),
        };
        for r in recs {
            s.ts_ms.push(r.ts_ms);
            s.open.push(r.open);
            s.high.push(r.high);
            s.low.push(r.low);
            s.close.push(r.close);
            s.vol.push(r.vol);
            s.oi_usd.push(r.oi_usd);
            s.funding_rate.push(r.funding_rate);
        }
        s
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AssetGroup {
    Crypto,
    UsEquity,
    Metals,
}

impl AssetGroup {
    pub fn as_str(&self) -> &'static str {
        match self {
            AssetGroup::Crypto => "CRYPTO",
            AssetGroup::UsEquity => "US_EQUITY",
            AssetGroup::Metals => "METALS",
        }
    }

    pub fn from_str(s: &str) -> Option<Self> {
        match s.trim().to_ascii_uppercase().as_str() {
            "CRYPTO" | "1" => Some(AssetGroup::Crypto),
            "US_EQUITY" | "STOCK" | "EQUITY" | "3" => Some(AssetGroup::UsEquity),
            "METALS" | "COMMODITY" | "4" => Some(AssetGroup::Metals),
            _ => None,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ClusterId {
    CryptoMajor,
    CryptoEquity,
    AiSemi,
    MegaTech,
    UsIndex,
    Metals,
}

impl ClusterId {
    pub fn as_str(&self) -> &'static str {
        match self {
            ClusterId::CryptoMajor => "CRYPTO_MAJOR",
            ClusterId::CryptoEquity => "CRYPTO_EQUITY",
            ClusterId::AiSemi => "AI_SEMI",
            ClusterId::MegaTech => "MEGA_TECH",
            ClusterId::UsIndex => "US_INDEX",
            ClusterId::Metals => "METALS",
        }
    }

    pub fn from_str(s: &str) -> Option<Self> {
        match s.trim().to_ascii_uppercase().as_str() {
            "CRYPTO_MAJOR" => Some(ClusterId::CryptoMajor),
            "CRYPTO_EQUITY" => Some(ClusterId::CryptoEquity),
            "AI_SEMI" => Some(ClusterId::AiSemi),
            "MEGA_TECH" => Some(ClusterId::MegaTech),
            "US_INDEX" => Some(ClusterId::UsIndex),
            "METALS" => Some(ClusterId::Metals),
            _ => None,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct InstrumentSpec {
    pub idx: usize,
    pub inst_id: &'static str,
    pub base: &'static str,
    pub group: AssetGroup,
    pub cluster: ClusterId,
    pub is_crypto_beta: bool,
    pub ct_val: f64,
    pub lot_sz: f64,
    pub min_sz: f64,
    pub tick_sz: f64,
    pub max_lever: u32,
}

pub const NUM_ACTIVE_SWAPS: usize = 24;

pub const ACTIVE_SWAPS: [InstrumentSpec; NUM_ACTIVE_SWAPS] = [
    InstrumentSpec { idx: 0,  inst_id: "BTC-USDT-SWAP",   base: "BTC",   group: AssetGroup::Crypto,   cluster: ClusterId::CryptoMajor,  is_crypto_beta: true,  ct_val: 0.01,  lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.1,     max_lever: 5 },
    InstrumentSpec { idx: 1,  inst_id: "ETH-USDT-SWAP",   base: "ETH",   group: AssetGroup::Crypto,   cluster: ClusterId::CryptoMajor,  is_crypto_beta: true,  ct_val: 0.1,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 2,  inst_id: "SOL-USDT-SWAP",   base: "SOL",   group: AssetGroup::Crypto,   cluster: ClusterId::CryptoMajor,  is_crypto_beta: true,  ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 3,  inst_id: "DOGE-USDT-SWAP",  base: "DOGE",  group: AssetGroup::Crypto,   cluster: ClusterId::CryptoMajor,  is_crypto_beta: true,  ct_val: 1000.0,lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.00001, max_lever: 5 },
    InstrumentSpec { idx: 4,  inst_id: "XAU-USDT-SWAP",   base: "XAU",   group: AssetGroup::Metals,   cluster: ClusterId::Metals,       is_crypto_beta: false, ct_val: 0.001, lot_sz: 1.0,  min_sz: 1.0,  tick_sz: 0.1,     max_lever: 5 },
    InstrumentSpec { idx: 5,  inst_id: "XAG-USDT-SWAP",   base: "XAG",   group: AssetGroup::Metals,   cluster: ClusterId::Metals,       is_crypto_beta: false, ct_val: 0.01,  lot_sz: 1.0,  min_sz: 1.0,  tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 6,  inst_id: "QQQ-USDT-SWAP",   base: "QQQ",   group: AssetGroup::UsEquity, cluster: ClusterId::UsIndex,      is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 7,  inst_id: "SPY-USDT-SWAP",   base: "SPY",   group: AssetGroup::UsEquity, cluster: ClusterId::UsIndex,      is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 8,  inst_id: "NVDA-USDT-SWAP",  base: "NVDA",  group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 9,  inst_id: "MU-USDT-SWAP",    base: "MU",    group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 10, inst_id: "MSTR-USDT-SWAP",  base: "MSTR",  group: AssetGroup::UsEquity, cluster: ClusterId::CryptoEquity, is_crypto_beta: true,  ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 11, inst_id: "INTC-USDT-SWAP",  base: "INTC",  group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.1,  min_sz: 0.1,  tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 12, inst_id: "AMD-USDT-SWAP",   base: "AMD",   group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 13, inst_id: "GOOGL-USDT-SWAP", base: "GOOGL", group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 14, inst_id: "TSLA-USDT-SWAP",  base: "TSLA",  group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 15, inst_id: "MRVL-USDT-SWAP",  base: "MRVL",  group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 16, inst_id: "AAPL-USDT-SWAP",  base: "AAPL",  group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 17, inst_id: "TSM-USDT-SWAP",   base: "TSM",   group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 18, inst_id: "ORCL-USDT-SWAP",  base: "ORCL",  group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 19, inst_id: "AVGO-USDT-SWAP",  base: "AVGO",  group: AssetGroup::UsEquity, cluster: ClusterId::AiSemi,       is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 20, inst_id: "META-USDT-SWAP",  base: "META",  group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 21, inst_id: "AMZN-USDT-SWAP",  base: "AMZN",  group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 22, inst_id: "MSFT-USDT-SWAP",  base: "MSFT",  group: AssetGroup::UsEquity, cluster: ClusterId::MegaTech,     is_crypto_beta: false, ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
    InstrumentSpec { idx: 23, inst_id: "COIN-USDT-SWAP",  base: "COIN",  group: AssetGroup::UsEquity, cluster: ClusterId::CryptoEquity, is_crypto_beta: true,  ct_val: 1.0,   lot_sz: 0.01, min_sz: 0.01, tick_sz: 0.01,    max_lever: 5 },
];

pub fn is_leveraged_etf_base(base: &str) -> bool {
    let b = base.trim().to_ascii_uppercase();
    if matches!(
        b.as_str(),
        "TQQQ"
            | "SQQQ"
            | "SOXL"
            | "SOXS"
            | "NVDL"
            | "NVDS"
            | "TSLL"
            | "TSLS"
            | "MSTU"
            | "MSTZ"
            | "AMDL"
            | "CONL"
            | "UVXY"
            | "SVXY"
            | "TMF"
            | "TMV"
            | "KORU"
            | "LABU"
            | "LABD"
            | "YINN"
            | "YANG"
            | "BOIL"
            | "KOLD"
            | "ANDD"
            | "ANUU"
            | "INTW"
    ) {
        return true;
    }
    b.starts_with("CSOP")
        && (b.ends_with("2L") || b.ends_with("2S") || b.ends_with("3L") || b.ends_with("3S"))
}

const MAX_DYNAMIC_SWAPS_REGISTRY: usize = 1024;

// Tests sharing this process-wide registry must serialize fixture changes.
#[cfg(test)]
pub static DYNAMIC_TEST_LOCK: std::sync::Mutex<()> = std::sync::Mutex::new(());

#[derive(Default)]
struct DynamicSwapRegistry {
    specs: Vec<&'static InstrumentSpec>,
    active_ids: Vec<&'static str>,
    active_until_ms: i64,
}

fn dynamic_registry() -> &'static std::sync::RwLock<DynamicSwapRegistry> {
    static REG: std::sync::OnceLock<std::sync::RwLock<DynamicSwapRegistry>> =
        std::sync::OnceLock::new();
    REG.get_or_init(|| std::sync::RwLock::new(DynamicSwapRegistry::default()))
}

#[allow(clippy::too_many_arguments)]
pub fn register_dynamic_instrument(
    raw_inst_id: &str,
    raw_base: &str,
    group: AssetGroup,
    cluster: ClusterId,
    is_crypto_beta: bool,
    ct_val: f64,
    lot_sz: f64,
    min_sz: f64,
    tick_sz: f64,
    max_lever: u32,
) -> Option<&'static InstrumentSpec> {
    let inst_up = raw_inst_id.trim().to_ascii_uppercase();
    let derived_base = inst_up.strip_suffix("-USDT-SWAP")?;
    let base_up = if raw_base.trim().is_empty() {
        derived_base.to_string()
    } else {
        raw_base.trim().to_ascii_uppercase()
    };
    if base_up.is_empty()
        || base_up != derived_base
        || !base_up.chars().all(|c| c.is_alphanumeric() || c == '_')
        || is_leveraged_etf_base(&base_up)
        || max_lever == 0
        || (group == AssetGroup::Crypto && !is_crypto_beta)
    {
        return None;
    }
    if !ct_val.is_finite()
        || ct_val <= 0.0
        || !lot_sz.is_finite()
        || lot_sz <= 0.0
        || !min_sz.is_finite()
        || min_sz <= 0.0
        || !tick_sz.is_finite()
        || tick_sz <= 0.0
    {
        return None;
    }
    if let Some(core) = ACTIVE_SWAPS
        .iter()
        .find(|s| s.inst_id == inst_up || s.base == base_up)
    {
        return Some(core);
    }

    let capped_lev = max_lever.clamp(1, MAX_STANDARD_LEVERAGE);
    let mut guard = match dynamic_registry().write() {
        Ok(g) => g,
        Err(p) => p.into_inner(),
    };

    if let Some(pos) = guard
        .specs
        .iter()
        .position(|s| s.inst_id == inst_up || s.base == base_up)
    {
        let existing = guard.specs[pos];
        let spec_ref = if (existing.ct_val - ct_val).abs() <= 1e-12
            && (existing.lot_sz - lot_sz).abs() <= 1e-12
            && (existing.min_sz - min_sz).abs() <= 1e-12
            && (existing.tick_sz - tick_sz).abs() <= 1e-12
            && existing.max_lever == capped_lev
            && existing.group == group
            && existing.cluster == cluster
            && existing.is_crypto_beta == is_crypto_beta
        {
            existing
        } else {
            let updated: &'static InstrumentSpec = Box::leak(Box::new(InstrumentSpec {
                idx: existing.idx,
                inst_id: existing.inst_id,
                base: existing.base,
                group,
                cluster,
                is_crypto_beta,
                ct_val,
                lot_sz,
                min_sz,
                tick_sz,
                max_lever: capped_lev,
            }));
            guard.specs[pos] = updated;
            updated
        };
        return Some(spec_ref);
    }

    if guard.specs.len() >= MAX_DYNAMIC_SWAPS_REGISTRY {
        return None;
    }

    let idx = NUM_ACTIVE_SWAPS + guard.specs.len();
    let leaked_inst: &'static str = Box::leak(inst_up.into_boxed_str());
    let leaked_base: &'static str = Box::leak(base_up.into_boxed_str());
    let leaked_spec: &'static InstrumentSpec = Box::leak(Box::new(InstrumentSpec {
        idx,
        inst_id: leaked_inst,
        base: leaked_base,
        group,
        cluster,
        is_crypto_beta,
        ct_val,
        lot_sz,
        min_sz,
        tick_sz,
        max_lever: capped_lev,
    }));
    guard.specs.push(leaked_spec);
    Some(leaked_spec)
}

// Keeping a spec for valuation and exits does not make it eligible for a new position.
pub fn replace_active_dynamic_ids(ids: Vec<&'static str>, active_until_ms: i64) {
    let mut guard = dynamic_registry().write().unwrap_or_else(|p| p.into_inner());
    guard.active_ids = ids;
    guard.active_until_ms = active_until_ms;
}

pub fn all_dynamic_instruments() -> Vec<&'static InstrumentSpec> {
    let guard = match dynamic_registry().read() {
        Ok(g) => g,
        Err(p) => p.into_inner(),
    };
    guard.specs.clone()
}

pub fn active_dynamic_instruments() -> Vec<&'static InstrumentSpec> {
    let guard = match dynamic_registry().read() {
        Ok(g) => g,
        Err(p) => p.into_inner(),
    };
    guard
        .specs
        .iter()
        .copied()
        .filter(|s| guard.active_ids.contains(&s.inst_id))
        .collect()
}

pub fn find_instrument(inst_id: &str) -> Option<&'static InstrumentSpec> {
    let trimmed = inst_id.trim();
    if trimmed.is_empty() {
        return None;
    }
    if let Some(s) = ACTIVE_SWAPS
        .iter()
        .find(|s| s.inst_id == trimmed || s.base == trimmed)
    {
        return Some(s);
    }
    let up = trimmed.to_ascii_uppercase();
    if let Some(s) = ACTIVE_SWAPS
        .iter()
        .find(|s| s.inst_id == up || s.base == up)
    {
        return Some(s);
    }
    let guard = match dynamic_registry().read() {
        Ok(g) => g,
        Err(p) => p.into_inner(),
    };
    guard
        .specs
        .iter()
        .copied()
        .find(|s| s.inst_id == up || s.base == up)
}

pub fn is_entry_eligible(spec: &InstrumentSpec) -> bool {
    if spec.idx < NUM_ACTIVE_SWAPS {
        return ACTIVE_SWAPS[spec.idx] == *spec;
    }
    let guard = dynamic_registry().read().unwrap_or_else(|p| p.into_inner());
    // Use the local clock, never a timestamp chosen by the RPC caller.
    let now = crate::rpc::now_epoch_ms();
    now > 0
        && now <= guard.active_until_ms
        && guard.active_ids.contains(&spec.inst_id)
        && guard.specs.get(spec.idx - NUM_ACTIVE_SWAPS).copied() == Some(spec)
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum Side {
    #[default]
    Long,
    Short,
}

impl Side {
    pub fn sign(&self) -> f64 {
        match self {
            Side::Long => 1.0,
            Side::Short => -1.0,
        }
    }
    pub fn as_str(&self) -> &'static str {
        match self {
            Side::Long => "long",
            Side::Short => "short",
        }
    }
    pub fn okx_open_side(&self) -> &'static str {
        match self {
            Side::Long => "buy",
            Side::Short => "sell",
        }
    }
    pub fn okx_close_side(&self) -> &'static str {
        match self {
            Side::Long => "sell",
            Side::Short => "buy",
        }
    }
    pub fn from_str(s: &str) -> Option<Self> {
        match s.to_ascii_lowercase().as_str() {
            "long" | "buy" | "1" | "+1" => Some(Side::Long),
            "short" | "sell" | "-1" => Some(Side::Short),
            _ => None,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum ExitProfile {
    SwingHybrid, // V9 legacy profile (V10 enforces 0% partial harvest across all profiles)
    #[default]
    RunnerPure,  // 100% full-size monotonic R-ladder + Chandelier trail (zero trims)
    ScalpTarget, // Fixed exchange TP + time-stall tightening
    AiCustom,    // Exchange hard SL + custom AI wake triggers
}

impl ExitProfile {
    pub fn as_str(&self) -> &'static str {
        match self {
            ExitProfile::SwingHybrid => "SWING_HYBRID",
            ExitProfile::RunnerPure => "RUNNER_PURE",
            ExitProfile::ScalpTarget => "SCALP_TARGET",
            ExitProfile::AiCustom => "AI_CUSTOM",
        }
    }
    pub fn from_str(s: &str) -> Self {
        match s.to_ascii_uppercase().as_str() {
            "RUNNER_PURE" | "RUNNER" | "1A" => ExitProfile::RunnerPure,
            "SCALP_TARGET" | "SCALP" => ExitProfile::ScalpTarget,
            "AI_CUSTOM" | "CUSTOM" | "AI" => ExitProfile::AiCustom,
            _ => ExitProfile::SwingHybrid,
        }
    }
}

#[derive(Debug, Clone, Default)]
pub struct LiveQuote {
    pub inst_id: String,
    pub bid1: f64,
    pub ask1: f64,
    pub bid_sz1: f64,
    pub ask_sz1: f64,
    pub depth5_bid_usd: f64,
    pub depth5_ask_usd: f64,
    pub mark_px: f64,
    pub last_px: f64,
    pub open_24h: f64,
    pub funding_rate: f64,
    pub ts_ms: i64,
}

#[derive(Debug, Clone, Default)]
pub struct AssetFlowIntel {
    pub smart_money_long_pct: f64, // 0..100, -1 if unavailable
    pub retail_ls_ratio: f64,
    pub top_pos_ratio: f64,
    pub oi_delta_4h_pct: f64,
    pub taker_buy_1h_pct: f64,
    pub options_pcr: f64,
}

#[derive(Debug, Clone, Default)]
pub struct IntelSnapshot {
    pub generated_at_ms: i64,
    pub fear_greed: f64, // 0..100, 50 default
    pub assets: [AssetFlowIntel; 4], // BTC=0, ETH=1, SOL=2, DOGE=3
    pub next_macro_blackout_in_min: i64, // <0 if none within 24h; [-20, +15] = active blackout
    pub next_macro_title: String,
}

#[derive(Debug, Clone)]
pub struct OpenPosition {
    pub inst_id: String,
    pub side: Side,
    pub contracts: f64,
    pub entry_px: f64,
    pub mark_px: f64,
    pub current_sl_px: f64,
    pub current_tp_px: Option<f64>,
    pub initial_risk_dist_px: f64, // IMMUTABLE post-fill! Fixes P14 recomputed-R bug.
    pub best_px: f64,              // Monotonic post-fill MFE anchor
    pub worst_px: f64,             // Monotonic post-fill MAE anchor
    pub sl_covered_contracts: f64,
    pub sl_algo_id: String,
    pub partial_harvest_done: bool,
    pub opened_at_ms: i64,
    pub profile: ExitProfile,
    pub stall_hours_limit: f64,
    pub custom_wake_above_px: Option<f64>,
    pub custom_wake_below_px: Option<f64>,
    pub leverage: u32,
    pub margin_usd: f64,
    pub entry_risk_pct: f64,
    pub genome_id: String,
    pub sl_algo_ids: Vec<String>,
}

impl Default for OpenPosition {
    fn default() -> Self {
        Self {
            inst_id: String::new(),
            side: Side::Long,
            contracts: 0.0,
            entry_px: 0.0,
            mark_px: 0.0,
            current_sl_px: 0.0,
            current_tp_px: None,
            initial_risk_dist_px: 0.0,
            best_px: 0.0,
            worst_px: 0.0,
            sl_covered_contracts: 0.0,
            sl_algo_id: String::new(),
            partial_harvest_done: false,
            opened_at_ms: 0,
            profile: ExitProfile::RunnerPure,
            stall_hours_limit: 16.0,
            custom_wake_above_px: None,
            custom_wake_below_px: None,
            leverage: 1,
            margin_usd: 0.0,
            entry_risk_pct: 0.0,
            genome_id: String::new(),
            sl_algo_ids: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, Default)]
pub struct AccountState {
    pub total_eq_usd: f64,
    pub avail_usdt_usd: f64,
    pub unit_nav: f64,
    pub peak_unit_nav: f64,
    pub twr_dd_pct: f64, // 0..100 (e.g., 3.97 means 3.97% drawdown)
    pub kill_switch: bool,
    pub pause_entries: bool,
    pub recent_losses_36h: u32,
    pub in_flight_open_symbols: Vec<String>,
    pub used_margin_usd: f64,
    pub consecutive_sl_36h: u32,
    pub dd20_flatten_paused: bool,
    pub sl_streak_paused: bool,
}

pub const NUM_ALPHAS: usize = 5;
pub const ALPHA_NAMES: [&str; NUM_ALPHAS] = [
    "INTRADAY_MOMENTUM",
    "PULLBACK_RECLAIM",
    "SQUEEZE_IGNITION",
    "TREND_CORE",
    "CLUSTER_RV",
];

#[derive(Debug, Clone)]
pub struct Genome {
    pub genome_id: String,
    pub weights: [f64; NUM_ALPHAS],
    pub min_readiness: f64,        // Soft readiness threshold (0..100, default 56.0)
    pub sl_atr_mult_1h: f64,       // Default 2.2
    pub tp_reward_r: f64,          // Default 1.8 (used by SCALP_TARGET / SWING_HYBRID)
    pub partial_harvest_r: f64,    // Default 0.95
    pub partial_harvest_frac: f64, // Default 0.0 (V10 bans partial harvest)
    pub mfe_shield_activate_r: f64,// Default 0.85
    pub mfe_shield_keep_frac: f64, // Default 0.55
    pub extreme_fear_max: f64,     // Default 18.0
    pub sm_squeeze_long_pct: f64,  // Default 70.0
    pub max_early_move_24h_pct: f64, // Default 7.5
    pub default_profile: ExitProfile,
    pub base_risk_pct: f64,        // Default 0.022, strictly clamped [0.020, 0.030]
    pub aplus_risk_pct: f64,       // Default 0.035, strictly clamped [0.025, 0.045]
    pub aplus_min_readiness: f64,  // Default 75.0
    pub be_trigger_r: f64,         // Default 0.55
    pub lock1_trigger_r: f64,      // Default 1.00
    pub lock1_keep_r: f64,         // Default 0.55
    pub trail_atr_mult: f64,       // Default 1.65
    pub stall_bars_4h: u32,        // Default 4
    pub invalidation_r: f64,       // Default -0.45
    pub leverage_cap_bias: f64,    // Default 1.0
    pub symbol_weights: [f64; NUM_ACTIVE_SWAPS], // Default [1.0; NUM_ACTIVE_SWAPS]
    pub parent_genome_id: String,
    pub generation: u64,           // Default 1
}

impl Default for Genome {
    fn default() -> Self {
        Self {
            genome_id: "v10.0_MultiHorizon_Runner".to_string(),
            weights: [0.24, 0.24, 0.20, 0.20, 0.12],
            min_readiness: 56.0,
            sl_atr_mult_1h: 2.2,
            tp_reward_r: 1.8,
            partial_harvest_r: 0.95,
            partial_harvest_frac: 0.0,
            mfe_shield_activate_r: 0.85,
            mfe_shield_keep_frac: 0.55,
            extreme_fear_max: 18.0,
            sm_squeeze_long_pct: 70.0,
            max_early_move_24h_pct: 7.5,
            default_profile: ExitProfile::RunnerPure,
            base_risk_pct: 0.022,
            aplus_risk_pct: 0.035,
            aplus_min_readiness: 75.0,
            be_trigger_r: 0.55,
            lock1_trigger_r: 1.00,
            lock1_keep_r: 0.55,
            trail_atr_mult: 1.65,
            stall_bars_4h: 4,
            invalidation_r: -0.45,
            leverage_cap_bias: 1.0,
            symbol_weights: [1.0; NUM_ACTIVE_SWAPS],
            parent_genome_id: String::new(),
            generation: 1,
        }
    }
}

#[derive(Debug, Clone)]
pub struct BanditCusumState {
    pub alpha_ewma_r: [f64; NUM_ALPHAS],
    pub alpha_counts: [u32; NUM_ALPHAS],
    pub effective_weights: [f64; NUM_ALPHAS],
    pub long_cusum_neg: f64,
    pub short_cusum_neg: f64,
    pub long_drift_alert: bool,
    pub short_drift_alert: bool,
    pub total_trades_observed: u32,
}

impl Default for BanditCusumState {
    fn default() -> Self {
        Self {
            alpha_ewma_r: [0.0; NUM_ALPHAS],
            alpha_counts: [0; NUM_ALPHAS],
            effective_weights: [0.24, 0.24, 0.20, 0.20, 0.12],
            long_cusum_neg: 0.0,
            short_cusum_neg: 0.0,
            long_drift_alert: false,
            short_drift_alert: false,
            total_trades_observed: 0,
        }
    }
}

#[derive(Debug, Clone, Default)]
pub struct AlphaOutput {
    pub scores: [f64; NUM_ALPHAS], // each clamped [-20.0, +20.0]
    pub suggested_sl_dist_px: f64,
    pub atr_1h: f64,
    pub atr_4h: f64,
    pub er_4h: f64,
    pub rs_rank_24: usize, // 1 = strongest 24h/4h relative strength, 24 = weakest
    pub chg_1h_pct: f64,
    pub chg_4h_pct: f64,
    pub chg_24h_pct: f64,
    pub l2_imbalance: f64, // [-1.0, +1.0]
    pub rationale: String,
}

#[derive(Debug, Clone, Default)]
pub struct SizingPlan {
    pub allowed: bool,
    pub block_code: String,
    pub block_reason: String,
    pub contracts: f64,
    pub leverage: u32,
    pub limit_px: f64,
    pub sl_px: f64,
    pub tp_px: Option<f64>,
    pub notional_usd: f64,
    pub margin_usd: f64,
    pub risk_usd: f64,
    pub risk_pct: f64,
    pub liq_px: f64,
    pub liq_safety_ratio: f64,
    pub spread_bps: f64,
    pub slippage_bps: f64,
    pub wide_stop_warning: bool,
    pub stop_dist_pct: f64,
    pub margin_loss_pct: f64,
}

#[derive(Debug, Clone)]
pub struct EntryCandidate {
    pub inst_id: String,
    pub group: &'static str,
    pub cluster: &'static str,
    pub side: Side,
    pub readiness: f64, // Continuous 0..100
    pub composite_forecast: f64, // [-20..+20]
    pub alpha_scores: [f64; NUM_ALPHAS],
    pub rs_rank_24: usize,
    pub suggested_profile: ExitProfile,
    pub sizing: SizingPlan,
    pub actionable: bool,
    pub veto_code: String,
    pub rationale: String,
    pub is_aplus: bool,
    pub setup_family: String,
    pub skip_reason: String,
}

impl Default for EntryCandidate {
    fn default() -> Self {
        Self {
            inst_id: String::new(),
            group: "CRYPTO",
            cluster: "CRYPTO_MAJOR",
            side: Side::Long,
            readiness: 0.0,
            composite_forecast: 0.0,
            alpha_scores: [0.0; NUM_ALPHAS],
            rs_rank_24: NUM_ACTIVE_SWAPS,
            suggested_profile: ExitProfile::RunnerPure,
            sizing: SizingPlan::default(),
            actionable: false,
            veto_code: String::new(),
            rationale: String::new(),
            is_aplus: false,
            setup_family: String::new(),
            skip_reason: String::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ExitActionKind {
    RepairMissingSl,
    MoveSl,
    PartialClose,
    FullClose,
    WakeAiDecision,
}

impl ExitActionKind {
    pub fn as_str(&self) -> &'static str {
        match self {
            ExitActionKind::RepairMissingSl => "REPAIR_SL",
            ExitActionKind::MoveSl => "MOVE_SL",
            ExitActionKind::PartialClose => "PARTIAL_CLOSE",
            ExitActionKind::FullClose => "FULL_CLOSE",
            ExitActionKind::WakeAiDecision => "WAKE_AI",
        }
    }
    pub fn priority(&self) -> u8 {
        match self {
            ExitActionKind::RepairMissingSl => 0,
            ExitActionKind::FullClose => 1,
            ExitActionKind::MoveSl => 2,
            ExitActionKind::PartialClose => 3,
            ExitActionKind::WakeAiDecision => 4,
        }
    }
}

#[derive(Debug, Clone)]
pub struct ExitAction {
    pub inst_id: String,
    pub kind: ExitActionKind,
    pub side: Side,
    pub target_sl_px: Option<f64>,
    pub close_fraction: Option<f64>, // e.g. 0.40 or 1.0
    pub cur_r: f64,                   // Strictly relative to immutable initial_risk_dist_px!
    pub mfe_r: f64,
    pub auto_executable: bool,
    pub reason: String,
}
