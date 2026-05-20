package main

import (
	"testing"
	"time"
)

func TestParseWindow(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(24 * time.Hour)

	tests := []struct {
		name      string
		fromS     string
		toS       string
		wantFrom  func() time.Time
		wantTo    func() time.Time
		wantErr   bool
		errSubstr string
	}{
		{
			name: "both omitted defaults to [today-365d, today]",
			// fromS, toS both empty
			wantFrom: func() time.Time { return now.AddDate(-1, 0, 0) },
			wantTo:   func() time.Time { return now },
		},
		{
			name:     "only from specified, to defaults to today",
			fromS:    "2025-01-15T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2025-01-15T00:00:00Z") },
			wantTo:   func() time.Time { return now },
		},
		{
			name:     "only to specified, from defaults to to-365d",
			toS:      "2025-03-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2024-03-01T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-03-01T00:00:00Z") },
		},
		{
			name:     "both specified",
			fromS:    "2025-01-01T00:00:00Z",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2025-01-01T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
		{
			name:     "both specified UTC+0 midnight",
			fromS:    "2025-01-01T12:30:00Z",
			toS:      "2025-06-01T23:59:59Z",
			wantFrom: func() time.Time { return mustParse("2025-01-01T12:30:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T23:59:59Z") },
		},
		{
			name:      "invalid from format",
			fromS:     "2025-01-01",
			wantErr:   true,
			errSubstr: "--from",
		},
		{
			name:      "invalid to format",
			toS:       "yesterday",
			wantErr:   true,
			errSubstr: "--to",
		},
		{
			name:     "from with timezone offset converts to UTC",
			fromS:    "2025-01-01T00:00:00+08:00",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2024-12-31T16:00:00Z") }, // +08:00 → UTC
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotFrom, gotTo, err := parseWindow(tt.fromS, tt.toS)

			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			wantF := tt.wantFrom()
			wantT := tt.wantTo()
			if !gotFrom.Equal(wantF) {
				t.Errorf("from: got %s, want %s", gotFrom.Format(time.RFC3339), wantF.Format(time.RFC3339))
			}
			if !gotTo.Equal(wantT) {
				t.Errorf("to: got %s, want %s", gotTo.Format(time.RFC3339), wantT.Format(time.RFC3339))
			}
		})
	}
}

func TestParseWindow_FromWithoutTo_ToDefaultsToToday(t *testing.T) {
	t.Parallel()
	// When only from is provided, to defaults to today (not from+365d).
	// This is the existing behavior in parseWindow.
	from, to, err := parseWindow("2025-01-01T00:00:00Z", "")
	if err != nil {
		t.Fatal(err)
	}
	wantFrom := mustParse("2025-01-01T00:00:00Z")
	if !from.Equal(wantFrom) {
		t.Errorf("from = %s, want %s", from, wantFrom)
	}
	// to should be today, not 2026-01-01
	now := time.Now().UTC().Truncate(24 * time.Hour)
	if !to.Equal(now) {
		t.Errorf("to = %s, want %s (today UTC midnight)", to, now)
	}
}

func TestParseWindow_ErrorsContainFlagName(t *testing.T) {
	t.Parallel()
	_, _, err := parseWindow("bad-date", "")
	if err == nil {
		t.Fatal("expected error for invalid --from")
	}
	// Error should mention --from so users know which flag to fix.
	if err.Error()[:6] != "--from" {
		t.Errorf("error = %q, want prefix '--from'", err.Error())
	}

	_, _, err = parseWindow("", "bad-date")
	if err == nil {
		t.Fatal("expected error for invalid --to")
	}
	if err.Error()[:4] != "--to" {
		t.Errorf("error = %q, want prefix '--to'", err.Error())
	}
}

func mustParse(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}
