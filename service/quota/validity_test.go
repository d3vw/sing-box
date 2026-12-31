package quota

import (
	"math"
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"
)

func TestExpiresAtAddsValidityToStartDate(t *testing.T) {
	for _, c := range []struct {
		start, validity string
		want            time.Time
	}{
		{"2026-10-01", "month", bjt(2026, 11, 1, 0, 0)},
		{"2026-11-15", "quarter", bjt(2027, 2, 15, 0, 0)},
		{"2026-10-01", "half_year", bjt(2027, 4, 1, 0, 0)},
		{"2026-10-01", "year", bjt(2027, 10, 1, 0, 0)},
		// A month from Jan 31 ends on the last day of February.
		{"2026-01-31", "month", bjt(2026, 2, 28, 0, 0)},
	} {
		got, ok, err := expiresAt(option.QuotaValidity{StartDate: c.start, Validity: c.validity})
		if err != nil || !ok || !got.Equal(c.want) {
			t.Fatalf("%s + %s: got %s, %v, %v; want %s", c.start, c.validity, got, ok, err, c.want)
		}
	}
}

func TestExpiresAtRejectsInvalidPeriods(t *testing.T) {
	if _, ok, err := expiresAt(option.QuotaValidity{}); ok || err != nil {
		t.Fatal("expected no period without start_date and validity")
	}
	for _, v := range []option.QuotaValidity{
		{StartDate: "2026-10-01"},
		{Validity: "month"},
		{StartDate: "2026/10/01", Validity: "month"},
		{StartDate: "2026-10-01", Validity: "week"},
	} {
		if _, _, err := expiresAt(v); err == nil {
			t.Fatalf("expected %+v to be rejected", v)
		}
	}
}

func TestValidUntilCountsToday(t *testing.T) {
	expiry := bjt(2026, 11, 1, 0, 0)
	for _, c := range []struct {
		now  time.Time
		left int
	}{
		{bjt(2026, 10, 23, 12, 0), 9},
		{bjt(2026, 10, 31, 23, 0), 1},
		{expiry, 0},
	} {
		lastDay, left := validUntil(expiry, c.now)
		if !lastDay.Equal(bjt(2026, 10, 31, 0, 0)) || left != c.left {
			t.Fatalf("at %s: got %s, %d left; want Oct 31, %d left", c.now, lastDay, left, c.left)
		}
	}
}

func TestPortalModernShowsExpiry(t *testing.T) {
	h, now := newTestDashboard(t)
	h.manager.userState(testInboundTag, testUserName).ExpiresAt = bjt(2026, 10, 27, 0, 0)
	page := h.buildPageAt(testInboundTag, testUserName, true, now)
	if page.Expiry == nil || *page.Expiry != (pageExpiry{Year: 2026, Month: 10, Day: 26, DaysLeft: 5, Tone: "warn"}) {
		t.Fatalf("unexpected expiry: %+v", page.Expiry)
	}
	if page.Self.ValidUntil != "2026-10-26" || page.Self.Expired {
		t.Fatalf("unexpected validity: %+v", page.Self)
	}
	page = h.buildPageAt(testInboundTag, testUserName, true, bjt(2026, 10, 28, 9, 0))
	if page.Expiry == nil || page.Expiry.DaysLeft != 0 || page.Expiry.Tone != "err" || !page.Self.Expired {
		t.Fatalf("expected expired, got %+v %+v", page.Expiry, page.Self)
	}
	var listed bool
	for _, u := range page.Users {
		listed = listed || u.UserName == testUserName && u.Expired && u.ValidUntil == "2026-10-26"
	}
	if !listed {
		t.Fatalf("expected the user list to show the expiry: %+v", page.Users)
	}
}

func TestPortalModernPaceFollowsTheUsersCycle(t *testing.T) {
	h, _ := newTestDashboard(t)
	state := h.manager.userState(testInboundTag, testUserName)
	expect := func(name string, now time.Time, want float64) {
		t.Helper()
		page := h.buildPageAt(testInboundTag, testUserName, false, now)
		if want < 0 {
			if page.Pace != nil {
				t.Fatalf("%s: expected no pace, got %v", name, *page.Pace)
			}
		} else if page.Pace == nil || math.Abs(*page.Pace-want) > 0.01 {
			t.Fatalf("%s: expected pace %v, got %v", name, want, page.Pace)
		}
	}
	// 7.75 of October's 31 days.
	expect("reset day", bjt(2026, 10, 8, 18, 0), 25)
	// The service ends 21 days in, before the reset.
	state.ExpiresAt = bjt(2026, 10, 22, 0, 0)
	expect("expiry before reset", bjt(2026, 10, 8, 0, 0), 100.0/3)
	// The service began within this cycle.
	state.StartDate = bjt(2026, 10, 12, 0, 0)
	expect("start within the cycle", bjt(2026, 10, 14, 12, 0), 25)
	// A renewal entered early still counts this cycle: 21 of Oct 1–22.
	state.StartDate = bjt(2026, 11, 1, 0, 0)
	expect("start ahead", bjt(2026, 10, 15, 0, 0), 14.0/21*100)
	state.StartDate = bjt(2026, 10, 12, 0, 0)
	// Without resets the service period is the cycle.
	h.manager.SetResetDay(0)
	state.StartDate, state.ExpiresAt = bjt(2026, 10, 1, 0, 0), bjt(2027, 1, 9, 0, 0)
	expect("service period", bjt(2026, 10, 31, 0, 0), 30)
	// A monthly quota runs from the user's own day: Nov 1 to Dec 1.
	state.MonthlyQuota = true
	expect("monthly quota", bjt(2026, 11, 16, 0, 0), 50)
	expect("expired", bjt(2027, 1, 10, 0, 0), -1)
	state.MonthlyQuota, state.StartDate, state.ExpiresAt = false, time.Time{}, time.Time{}
	expect("no cycle", bjt(2026, 11, 16, 0, 0), -1)
}

func TestPortalModernForecastRunsToEarlierOfResetAndExpiry(t *testing.T) {
	h, now := newTestDashboard(t)
	state := h.manager.userState(testInboundTag, testUserName)
	end := func(page pageData) string {
		if page.Forecast == nil {
			return ""
		}
		return page.Forecast.End
	}
	// Without reset_day the forecast runs to expiry.
	h.manager.SetResetDay(0)
	state.ExpiresAt = bjt(2026, 12, 1, 0, 0)
	page := h.buildPageAt(testInboundTag, testUserName, false, now)
	if end(page) != "expiry" || page.Daily.Budget == "" || page.Reset != nil {
		t.Fatalf("expected a forecast and budget to expiry without reset_day, got %+v", page.Forecast)
	}
	// The Nov 1 reset comes before the Dec 1 expiry.
	h.manager.SetResetDay(1)
	if page = h.buildPageAt(testInboundTag, testUserName, false, now); end(page) != "reset" {
		t.Fatal("expected the forecast to run to the earlier reset")
	}
	// An expiry before the reset ends the forecast there.
	state.ExpiresAt = bjt(2026, 10, 27, 0, 0)
	if page = h.buildPageAt(testInboundTag, testUserName, false, now); end(page) != "expiry" {
		t.Fatal("expected the forecast to run to the earlier expiry")
	}
	// Once expired, only the reset is left to forecast to.
	h.manager.SetResetDay(0)
	if page = h.buildPageAt(testInboundTag, testUserName, false, bjt(2026, 10, 28, 9, 0)); page.Forecast != nil {
		t.Fatal("expected no forecast once expired without reset_day")
	}
}
