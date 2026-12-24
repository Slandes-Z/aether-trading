package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRadarDigestIsInformationalAndOmitsStaleHeadlines(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"updatedAtMs":1800000000000,"totalSwapsScanned":137,"topMovers":[{"base":"TEST"}],"recentNews":[{"title":"quote\n\u001b[31m"}]}`)
	if err := os.WriteFile(filepath.Join(dir, "radar_latest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	now := time.UnixMilli(1800000001000)
	printRadarDigest(&b, dir, false, now)
	s := b.String()
	if strings.Count(s, "\n") != 2 || strings.Contains(s, "\x1b") || !strings.Contains(s, "observation-only") || !strings.Contains(s, "scanned=137") || !strings.Contains(s, "[external]") {
		t.Fatalf("bad radar output: %q", s)
	}
	for _, offset := range []time.Duration{-time.Hour, time.Hour} {
		b.Reset()
		printRadarDigest(&b, dir, true, now.Add(offset))
		if !strings.Contains(b.String(), "stale") || strings.Contains(b.String(), "quote") || strings.Contains(b.String(), "TEST") {
			t.Fatalf("unexpected stale output: %q", b.String())
		}
	}
}
