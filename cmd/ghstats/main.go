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
		fromS   = flag.String("from", "", "window start (RFC3339); default = today - 365d")
		toS     = flag.String("to", "", "window end (RFC3339); default = today")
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
	to := time.Now().UTC().Truncate(24 * time.Hour)
	if toS != "" {
		v, err := time.Parse(time.RFC3339, toS)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--to: %w", err)
		}
		to = v.UTC()
	}
	from := to.AddDate(-1, 0, 0)
	if fromS != "" {
		v, err := time.Parse(time.RFC3339, fromS)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("--from: %w", err)
		}
		from = v.UTC()
	}
	return from, to, nil
}
