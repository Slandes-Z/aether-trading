package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aether-v9/pkg/contracts"
)

// This snapshot is informational. Never turn a headline or a cached ranking
// into an order instruction, including when the CLI falls back to local data.
func printRadarDigest(w io.Writer, stateDir string, allowDynamic bool, now time.Time) {
	raw, err := os.ReadFile(filepath.Join(stateDir, "radar_latest.json"))
	if err != nil {
		return
	}
	var snap contracts.RadarSnapshotFile
	if json.Unmarshal(raw, &snap) != nil || snap.UpdatedAtMs <= 0 || snap.TotalSwapsScanned < 1 {
		return
	}
	updated := time.UnixMilli(snap.UpdatedAtMs).UTC().Format(time.RFC3339)
	age := now.UnixMilli() - snap.UpdatedAtMs
	if age < 0 || age > contracts.DynamicPoolMaxAgeMs {
		fmt.Fprintf(w, "RADAR | stale snapshot %s (ranking omitted)\n", updated)
		return
	}
	mode := "observation-only"
	if allowDynamic {
		mode = "opted-in (gateway checks required)"
	}
	movers := make([]string, 0, 6)
	for _, m := range snap.TopMovers {
		if len(movers) == 6 {
			break
		}
		tag := ""
		if !m.IsCore24 {
			tag = "*"
		}
		movers = append(movers, fmt.Sprintf("%s%s(15m=%+.1f%%,24h=%+.1f%%,$%.0fM)", strconv.Quote(m.Base), tag, m.Chg15mPct, m.Chg24hPct, m.Vol24hUsd/1e6))
	}
	fmt.Fprintf(w, "RADAR | %s | scanned=%d liquid=%d activeDynamic=%d | * dynamic: %s | %s\n", updated, snap.TotalSwapsScanned, snap.LiquidSwapsCount, len(snap.ActiveDynamicSwaps), mode, strings.Join(movers, " "))
	for i, n := range snap.RecentNews {
		if i >= 3 {
			break
		}
		fmt.Fprintf(w, "NEWS_RADAR [external] | %q %q\n", strings.Join(n.Coins, ","), n.Title)
	}
}
