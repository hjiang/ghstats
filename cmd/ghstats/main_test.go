package main

import (
	"testing"
	"time"
)

func TestParseWindow(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(24 * time.Hour)

	tests := []struct {
		name     string
		fromS    string
		toS      string
		wantFrom func() time.Time
		wantTo   func() time.Time
		wantErr  bool
		// errSubstr is checked with strings.Contains when wantErr is true.
		// Omitting it means any error is acceptable.
		errSubstr string
	}{
		// ── defaults ──
		{
			name:     "both omitted defaults to [today-365d, today]",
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

		// ── RFC3339 (existing format) ──
		{
			name:     "both RFC3339",
			fromS:    "2025-01-01T00:00:00Z",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2025-01-01T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
		{
			name:     "RFC3339 with non-midnight times",
			fromS:    "2025-01-01T12:30:00Z",
			toS:      "2025-06-01T23:59:59Z",
			wantFrom: func() time.Time { return mustParse("2025-01-01T12:30:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T23:59:59Z") },
		},
		{
			name:     "RFC3339 with timezone offset converts to UTC",
			fromS:    "2025-01-01T00:00:00+08:00",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2024-12-31T16:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},

		// ── date-only (YYYY-MM-DD) ──
		{
			name:     "date-only from and to",
			fromS:    "2025-01-01",
			toS:      "2025-06-01",
			wantFrom: func() time.Time { return mustParse("2025-01-01T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
		{
			name:     "date-only from with RFC3339 to",
			fromS:    "2025-01-15",
			toS:      "2025-06-01T12:00:00Z",
			wantFrom: func() time.Time { return mustParse("2025-01-15T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T12:00:00Z") },
		},

		// ── relative durations for --from (relative to --to) ──
		{
			name:     "--from -90d",
			fromS:    "-90d",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2025-03-03T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
		{
			name:     "--from -6mo",
			fromS:    "-6mo",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2024-12-01T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
		{
			name:     "--from -2y",
			fromS:    "-2y",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2023-06-01T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},
		{
			name:     "--from -12w",
			fromS:    "-12w",
			toS:      "2025-06-01T00:00:00Z",
			wantFrom: func() time.Time { return mustParse("2025-03-09T00:00:00Z") },
			wantTo:   func() time.Time { return mustParse("2025-06-01T00:00:00Z") },
		},

		// ── relative durations for --to (relative to now) ──
		{
			name:     "--to -6mo (relative to now, from defaults to to-365d)",
			toS:      "-6mo",
			wantFrom: func() time.Time { return now.AddDate(0, -6, 0).AddDate(-1, 0, 0) },
			wantTo:   func() time.Time { return now.AddDate(0, -6, 0) },
		},
		{
			name:     "--to now (explicit today)",
			toS:      "now",
			wantFrom: func() time.Time { return now.AddDate(-1, 0, 0) },
			wantTo:   func() time.Time { return now },
		},

		// ── errors ──
		{
			name:      "invalid from (garbage)",
			fromS:     "garbage",
			wantErr:   true,
			errSubstr: "--from",
		},
		{
			name:      "invalid to (garbage)",
			toS:       "yesterday",
			wantErr:   true,
			errSubstr: "--to",
		},
		{
			name:      "invalid relative unit",
			fromS:     "-10x",
			wantErr:   true,
			errSubstr: "--from",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotFrom, gotTo, err := parseWindow(tt.fromS, tt.toS)

			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tt.errSubstr != "" {
					if !contains(err.Error(), tt.errSubstr) {
						t.Errorf("error %q does not contain %q", err.Error(), tt.errSubstr)
					}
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

func TestParseRelativeDuration(t *testing.T) {
	t.Parallel()
	ref := mustParse("2025-06-01T00:00:00Z")

	tests := []struct {
		name    string
		input   string
		want    time.Time
		wantErr bool
	}{
		{"90 days", "-90d", mustParse("2025-03-03T00:00:00Z"), false},
		{"6 months", "-6mo", mustParse("2024-12-01T00:00:00Z"), false},
		{"2 years", "-2y", mustParse("2023-06-01T00:00:00Z"), false},
		{"12 weeks", "-12w", mustParse("2025-03-09T00:00:00Z"), false},
		{"1 day", "-1d", mustParse("2025-05-31T00:00:00Z"), false},
		{"0 days (no-op)", "-0d", mustParse("2025-06-01T00:00:00Z"), false},
		{"missing minus", "6mo", time.Time{}, true},
		{"bad unit", "-10x", time.Time{}, true},
		{"no number", "-d", time.Time{}, true},
		{"empty", "", time.Time{}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseRelativeDuration(tt.input, ref)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got.Format(time.RFC3339), tt.want.Format(time.RFC3339))
			}
		})
	}
}

func TestParseTime(t *testing.T) {
	t.Parallel()
	ref := mustParse("2025-06-01T00:00:00Z")

	tests := []struct {
		name    string
		s       string
		want    time.Time
		wantErr bool
	}{
		{"date-only", "2025-01-15", mustParse("2025-01-15T00:00:00Z"), false},
		{"RFC3339", "2025-01-15T12:30:00Z", mustParse("2025-01-15T12:30:00Z"), false},
		{"relative -6mo", "-6mo", mustParse("2024-12-01T00:00:00Z"), false},
		{"now", "now", ref, false},
		{"empty", "", ref, false}, // empty treated as "now" / reference
		{"garbage", "garbage", time.Time{}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseTime(tt.s, ref)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got.Format(time.RFC3339), tt.want.Format(time.RFC3339))
			}
		})
	}
}

func TestParseWindow_ErrorsContainFlagName(t *testing.T) {
	t.Parallel()
	_, _, err := parseWindow("garbage", "")
	if err == nil {
		t.Fatal("expected error for invalid --from")
	}
	if !contains(err.Error(), "--from") {
		t.Errorf("error = %q, want it to mention '--from'", err.Error())
	}

	_, _, err = parseWindow("", "garbage")
	if err == nil {
		t.Fatal("expected error for invalid --to")
	}
	if !contains(err.Error(), "--to") {
		t.Errorf("error = %q, want it to mention '--to'", err.Error())
	}
}

func mustParse(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
