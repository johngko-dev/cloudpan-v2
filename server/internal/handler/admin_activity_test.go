package handler

import (
	"testing"
	"time"

	"cloudpan/internal/model"
)

func TestBuildActivityDays(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 24, 15, 30, 0, 0, loc)
	logs := []model.AuditLog{
		{UserID: 1, CreatedAt: now.Add(-2 * time.Hour)},
		{UserID: 1, CreatedAt: now.Add(-time.Hour)},
		{UserID: 2, CreatedAt: now.Add(-time.Hour)},
		{UserID: 3, CreatedAt: now.AddDate(0, 0, -7)}, // 超出窗口
	}
	users := []model.User{{CreatedAt: now.AddDate(0, 0, -1)}, {CreatedAt: now.AddDate(0, 0, -1)}}
	days := buildActivityDays(logs, users, now)
	if len(days) != 7 {
		t.Fatalf("got %d days, want 7", len(days))
	}
	if days[0].Date != "2026-12-18" || days[6].Date != "2026-12-24" {
		t.Fatalf("unexpected range: %+v", days)
	}
	if days[6].Operations != 3 || days[6].ActiveUsers != 2 {
		t.Fatalf("unexpected today aggregation: %+v", days[6])
	}
	if days[5].NewUsers != 2 {
		t.Fatalf("unexpected new users: %+v", days[5])
	}
	for _, d := range days[:5] {
		if d.Operations != 0 {
			t.Fatalf("empty day should remain zero: %+v", d)
		}
	}
}

func TestBuildActivityDaysEmpty(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	days := buildActivityDays(nil, nil, now)
	if len(days) != 7 || days[6].Operations != 0 || days[6].ActiveUsers != 0 {
		t.Fatalf("unexpected empty result: %+v", days)
	}
}
