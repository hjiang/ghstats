// Command ghstats generates an HTML productivity report for a GitHub
// organization over the most recent 365 days.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/hjiang/ghstats/internal/auth"
	"github.com/hjiang/ghstats/internal/cache"
	gh "github.com/hjiang/ghstats/internal/github"
	"github.com/hjiang/ghstats/internal/render"
	"github.com/hjiang/ghstats/internal/runner"
)

const version = "0.0.1-dev"

// stringSetFlag implements flag.Value for repeatable --exclude-repo flags.
type stringSetFlag map[string]bool

func (s stringSetFlag) String() string {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	return fmt.Sprintf("%v", keys)
}
func (s stringSetFlag) Set(v string) error { s[v] = true; return nil }

func main() {
	var (
		org     = flag.String("org", "", "GitHub organization (required)")
		token   = flag.String("token", "", "GitHub token (overrides $GITHUB_TOKEN and `gh auth token`)")
		outDir  = flag.String("out", "./report", "output directory")
		cacheD  = flag.String("cache", "./.cache", "cache directory")
		refresh = flag.String("refresh", "", "invalidate cache: 'all', or namespace ('prs','commits','repos','members','langs')")
		fromS   = flag.String("from", "", "window start: RFC3339, YYYY-MM-DD, or relative (e.g. -6mo, -90d); default = to - 365d")
		toS     = flag.String("to", "", "window end: RFC3339, YYYY-MM-DD, 'now', or relative (e.g. -6mo); default = today")
		showVer = flag.Bool("version", false, "print version and exit")
	)
	exclude := stringSetFlag{}
	flag.Var(&exclude, "exclude-repo", "exclude a repo from metrics (repeatable)")
	flag.Parse()

	if *showVer {
		fmt.Println(version)
		return
	}
	if *org == "" {
		log.Fatal("--org is required")
	}

	from, to, err := parseWindow(*fromS, *toS)
	if err != nil {
		log.Fatal(err)
	}

	tok, err := auth.Default(*token).Resolve()
	if err != nil {
		log.Fatal(err)
	}

	c, err := cache.Open(*cacheD)
	if err != nil {
		log.Fatal(err)
	}
	if *refresh != "" {
		ns := *refresh
		if ns == "all" {
			ns = ""
		}
		if err := c.Invalidate(ns); err != nil {
			log.Fatal(err)
		}
	}

	ctx := context.Background()
	start := time.Now()
	r := &runner.Runner{
		Client:       gh.NewRealClient(ctx, tok),
		Cache:        c,
		Progress:     func(s string) { fmt.Fprintf(os.Stderr, "  %s\n", s) },
		ExcludeRepos: map[string]bool(exclude),
	}
	fmt.Fprintf(os.Stderr, "ghstats: %s, window %s → %s\n", *org, from.Format("2006-01-02"), to.Format("2006-01-02"))
	rep, err := r.Run(ctx, *org, from, to)
	if err != nil {
		log.Fatal(err)
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := render.Render(rep, *outDir); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("ghstats %s — wrote %s/index.html (%d users, %d repos, %s elapsed)\n",
		version, *outDir, len(rep.Users), len(rep.Repos), time.Since(start).Round(time.Second))
}

func parseWindow(fromS, toS string) (time.Time, time.Time, error) {
	now := time.Now().UTC().Truncate(24 * time.Hour)

	to := now
	if toS != "" {
		v, err := parseTime(toS, now)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--to: %w", err)
		}
		to = v
	}

	from := to.AddDate(-1, 0, 0)
	if fromS != "" {
		v, err := parseTime(fromS, to)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--from: %w", err)
		}
		from = v
	}
	return from, to, nil
}

// parseTime parses a time string using the reference time for relative
// durations. Accepted formats (tried in order):
//   - empty or "now" → reference time truncated to midnight UTC
//   - relative: -Nd, -Nw, -Nmo, -Ny (e.g. -90d, -6mo) → reference minus duration
//   - date-only: YYYY-MM-DD → midnight UTC
//   - RFC3339: full timestamp with optional offset
func parseTime(s string, ref time.Time) (time.Time, error) {
	if s == "" || s == "now" {
		return ref.Truncate(24 * time.Hour), nil
	}
	if s[0] == '-' {
		return parseRelativeDuration(s, ref)
	}
	// date-only: YYYY-MM-DD
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	// RFC3339
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("cannot parse %q: expected RFC3339, YYYY-MM-DD, or relative duration (-Nd/-Nw/-Nmo/-Ny)", s)
}

// parseRelativeDuration parses strings like "-90d", "-6mo", "-2y", "-12w"
// and returns ref minus the given duration.
func parseRelativeDuration(s string, ref time.Time) (time.Time, error) {
	if len(s) < 2 || s[0] != '-' {
		return time.Time{}, fmt.Errorf("relative duration must start with '-': %q", s)
	}
	unit := s[len(s)-1]
	numStr := s[1 : len(s)-1]

	// Two-character unit: "mo"
	if unit == 'o' && len(s) >= 3 && s[len(s)-2] == 'm' {
		numStr = s[1 : len(s)-2]
		n, err := parseNonNegInt(numStr)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid number in %q: %w", s, err)
		}
		return ref.AddDate(0, -n, 0), nil
	}

	n, err := parseNonNegInt(numStr)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid number in %q: %w", s, err)
	}

	switch unit {
	case 'd':
		return ref.AddDate(0, 0, -n), nil
	case 'w':
		return ref.AddDate(0, 0, -n*7), nil
	case 'y':
		return ref.AddDate(-n, 0, 0), nil
	default:
		return time.Time{}, fmt.Errorf("unknown unit in %q: expected d, w, mo, or y", s)
	}
}

func parseNonNegInt(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty number")
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("non-digit character %q in %q", c, s)
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
