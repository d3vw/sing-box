package quota

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestBeijingDailyGroupsOnBeijingMidnight(t *testing.T) {
	store, err := OpenHistory(filepath.Join(t.TempDir(), "history.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// 00:30 BJT on 14 Nov is 16:30 UTC on 13 Nov, so a UTC day bucket would
	// file it on the 13th.
	at := time.Date(2026, 11, 13, 16, 30, 0, 0, time.UTC)
	store.lastFlush = at.Add(-time.Minute)
	_, down := store.Counters(HistoryDimensions{InboundTag: "ss-in", UserName: "a"})
	down.Add(1000)
	if err = store.Flush(at); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 11, 14, 0, 0, 0, 0, quotaLocation)
	daily, err := store.BeijingDaily(context.Background(), from, at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if daily["2026-11-14"] != 1000 || len(daily) != 1 {
		t.Fatalf("daily: %v", daily)
	}
}

func TestHistoryFlushQueryAndTop(t *testing.T) {
	store, err := OpenHistory(filepath.Join(t.TempDir(), "history.db"), 90)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	store.lastFlush = base
	uplink, downlink := store.Counters(HistoryDimensions{InboundTag: "ss-in", UserName: "alice", InboundType: "shadowsocks", Protocol: "tls", Target: "example.com"})
	uplink.Add(600)
	downlink.Add(1200)
	if err = store.Flush(base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	uplink.Add(300)
	downlink.Add(300)
	if err = store.Flush(base.Add(time.Hour + time.Minute)); err != nil {
		t.Fatal(err)
	}

	points, err := store.Query(context.Background(), HistoryQuery{From: base, To: base.Add(24 * time.Hour), Granularity: "day"})
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 1 || points[0].UplinkBytes != 900 || points[0].DownlinkBytes != 1500 || points[0].ActiveUsers != 1 {
		t.Fatalf("unexpected points: %+v", points)
	}
	top, err := store.Top(context.Background(), HistoryQuery{From: base, To: base.Add(24 * time.Hour)}, "target", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 1 || top[0].Target != "example.com" || top[0].UsedBytes != 2400 {
		t.Fatalf("unexpected top: %+v", top)
	}
}

func TestHistoryBoundsTargetCardinality(t *testing.T) {
	store, err := OpenHistory(filepath.Join(t.TempDir(), "history.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 0; i < maxHistorySeries+100; i++ {
		store.Counters(HistoryDimensions{InboundTag: "ss-in", UserName: "alice", Protocol: "tcp", Target: strconv.Itoa(i)})
	}
	if got := len(store.counters); got > maxHistorySeries+1 {
		t.Fatalf("history series grew to %d", got)
	}
	if store.counters[HistoryDimensions{InboundTag: "ss-in", UserName: "alice", Protocol: "tcp", Target: historyOtherTarget}] == nil {
		t.Fatal("missing overflow target")
	}
}

func TestHistoryRejectsInvalidGranularity(t *testing.T) {
	store, err := OpenHistory(filepath.Join(t.TempDir(), "history.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	_, err = store.Query(context.Background(), HistoryQuery{From: time.Now().Add(-time.Hour), To: time.Now(), Granularity: "week"})
	if err == nil {
		t.Fatal("expected invalid granularity error")
	}
}
