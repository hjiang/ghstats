package analyzer

import (
	"math"
	"sort"
	"time"

	gh "github.com/hjiang/ghstats/internal/github"
)

// Analyze is a pure transformation: RawData -> Report. No I/O, no clock.
//
// Preconditions:
//   - raw.From is before raw.To
//   - raw.Repos / raw.Members are deduplicated upstream by the client
//   - Every PR's Repo/Author are non-empty
//
// Postconditions:
//   - Report.Users contains only humans with ≥1 contribution in window,
//     sorted by Login
//   - All Languages maps are non-nil (possibly empty)
//   - Percentiles are zero when the sample set is empty
func Analyze(raw RawData) Report {
	r := Report{
		Org:    raw.Org,
		From:   raw.From,
		To:     raw.To,
		Totals: Totals{Languages: map[string]int64{}},
	}

	memberSet := map[string]gh.User{}
	for _, u := range raw.Members {
		memberSet[u.Login] = u
	}

	// Per-user accumulators, only allocated when a user first contributes.
	users := map[string]*userAcc{}
	get := func(login string) *userAcc {
		if u, ok := users[login]; ok {
			return u
		}
		a := newUserAcc(login)
		users[login] = a
		return a
	}

	// Per-repo accumulators.
	repos := map[string]*repoAcc{}
	for _, repo := range raw.Repos {
		repos[repo.Name] = &repoAcc{Repo: repo, contributors: map[string]struct{}{}}
	}

	// --- PRs ---------------------------------------------------------
	for _, repo := range raw.Repos {
		for _, pr := range raw.PRsByRepo[repo.Name] {
			ra := repos[repo.Name]
			ra.PRsOpened++
			ra.LinesAdded += pr.Additions
			ra.LinesRemoved += pr.Deletions
			r.Totals.PRsOpened++
			r.Totals.LinesAdded += pr.Additions
			r.Totals.LinesRemoved += pr.Deletions

			switch pr.State {
			case gh.PRStateMerged:
				ra.PRsMerged++
				r.Totals.PRsMerged++
			case gh.PRStateClosed:
				ra.PRsClosed++
				r.Totals.PRsClosed++
			}

			// Author attribution — only if author is a non-bot member.
			if isActiveCandidate(memberSet, pr.Author) {
				ua := get(pr.Author)
				ua.PRsOpened++
				ua.LinesAdded += pr.Additions
				ua.LinesRemoved += pr.Deletions
				ua.touchDay(pr.CreatedAt)
				ua.repoTouch(repo.Name).PRs++
				ra.contributors[pr.Author] = struct{}{}

				switch pr.State {
				case gh.PRStateMerged:
					ua.PRsMerged++
					ua.ttm = append(ua.ttm, pr.MergedAt.Sub(pr.CreatedAt))
				case gh.PRStateClosed:
					ua.PRsClosed++
				}

				if !pr.FirstReviewAt.IsZero() {
					ua.ttfr = append(ua.ttfr, pr.FirstReviewAt.Sub(pr.CreatedAt))
				}
			}

			// Reviewer attribution.
			seenReviewer := map[string]bool{}
			for _, reviewer := range pr.ReviewersByLogin {
				if reviewer == pr.Author || seenReviewer[reviewer] {
					continue
				}
				seenReviewer[reviewer] = true
				if !isActiveCandidate(memberSet, reviewer) {
					continue
				}
				ua := get(reviewer)
				ua.ReviewsSubmitted++
				r.Totals.ReviewsSubmitted++
				if !pr.FirstReviewAt.IsZero() {
					ua.touchDay(pr.FirstReviewAt)
				}
				ua.repoTouch(repo.Name).Reviews++
				ra.contributors[reviewer] = struct{}{}
			}
		}
	}

	// --- Commits -----------------------------------------------------
	for _, repo := range raw.Repos {
		for _, c := range raw.CommitsByRepo[repo.Name] {
			ra := repos[repo.Name]
			ra.Commits++
			r.Totals.Commits++

			if !isActiveCandidate(memberSet, c.Author) {
				continue
			}
			ua := get(c.Author)
			ua.Commits++
			ua.touchDay(c.CommittedAt)
			ua.repoTouch(repo.Name).Commits++
			ra.contributors[c.Author] = struct{}{}
		}
	}

	// --- Languages: org-wide totals + per-user weighting -------------
	for repo, langs := range raw.LanguagesByRepo {
		for lang, bytes := range langs {
			r.Totals.Languages[lang] += bytes
		}
		// Attribute languages to users who contributed to *this* repo.
		for _, ua := range users {
			if _, touched := ua.repos[repo]; touched {
				for lang, bytes := range langs {
					ua.languages[lang] += bytes
				}
			}
		}
	}

	// --- Build sorted Users slice ------------------------------------
	logins := make([]string, 0, len(users))
	for login := range users {
		logins = append(logins, login)
	}
	sort.Strings(logins)
	for _, login := range logins {
		ua := users[login]
		ur := ua.finalize()
		r.Users = append(r.Users, ur)
	}
	r.Totals.ActiveDevelopers = len(r.Users)

	// --- Build sorted Repos slice ------------------------------------
	repoNames := make([]string, 0, len(repos))
	for name := range repos {
		repoNames = append(repoNames, name)
	}
	sort.Strings(repoNames)
	for _, name := range repoNames {
		ra := repos[name]
		r.Repos = append(r.Repos, RepoSummary{
			Name:               ra.Repo.Name,
			IsFork:             ra.Repo.IsFork,
			IsArchived:         ra.Repo.IsArchived,
			Commits:            ra.Commits,
			PRsOpened:          ra.PRsOpened,
			PRsMerged:          ra.PRsMerged,
			PRsClosed:          ra.PRsClosed,
			LinesAdded:         ra.LinesAdded,
			LinesRemoved:       ra.LinesRemoved,
			UniqueContributors: len(ra.contributors),
		})
	}

	// --- Timeline ----------------------------------------------------
	r.Timeline = buildTimeline(raw, memberSet)

	return r
}

// --- Helpers ----------------------------------------------------------

// isActiveCandidate returns true iff login is a known org member and
// not a bot.
func isActiveCandidate(members map[string]gh.User, login string) bool {
	if login == "" {
		return false
	}
	m, ok := members[login]
	if !ok {
		return false
	}
	return !m.IsBot
}

type repoAcc struct {
	Repo         gh.Repo
	Commits      int
	PRsOpened    int
	PRsMerged    int
	PRsClosed    int
	LinesAdded   int
	LinesRemoved int
	contributors map[string]struct{}
}

type userAcc struct {
	login            string
	Commits          int
	PRsOpened        int
	PRsMerged        int
	PRsClosed        int
	ReviewsSubmitted int
	LinesAdded       int
	LinesRemoved     int

	ttm       []time.Duration // merged-PR durations
	ttfr      []time.Duration // first-review durations
	dailyHits map[string]int  // "YYYY-MM-DD" -> count; key set = active days
	languages map[string]int64
	repos     map[string]*RepoContribution
}

func newUserAcc(login string) *userAcc {
	return &userAcc{
		login:     login,
		dailyHits: map[string]int{},
		languages: map[string]int64{},
		repos:     map[string]*RepoContribution{},
	}
}

func (u *userAcc) touchDay(t time.Time) {
	u.dailyHits[t.UTC().Format("2006-01-02")]++
}

func (u *userAcc) repoTouch(name string) *RepoContribution {
	rc, ok := u.repos[name]
	if !ok {
		rc = &RepoContribution{Repo: name}
		u.repos[name] = rc
	}
	return rc
}

func (u *userAcc) finalize() UserReport {
	med, p90 := percentiles(u.ttm)
	rmed, rp90 := percentiles(u.ttfr)

	tops := make([]RepoContribution, 0, len(u.repos))
	for _, rc := range u.repos {
		tops = append(tops, *rc)
	}
	sort.Slice(tops, func(i, j int) bool {
		ai := tops[i].Commits + tops[i].PRs + tops[i].Reviews
		aj := tops[j].Commits + tops[j].PRs + tops[j].Reviews
		if ai != aj {
			return ai > aj
		}
		return tops[i].Repo < tops[j].Repo
	})

	return UserReport{
		Login:                   u.login,
		Commits:                 u.Commits,
		PRsOpened:               u.PRsOpened,
		PRsMerged:               u.PRsMerged,
		PRsClosed:               u.PRsClosed,
		ReviewsSubmitted:        u.ReviewsSubmitted,
		LinesAdded:              u.LinesAdded,
		LinesRemoved:            u.LinesRemoved,
		MedianTimeToMerge:       med,
		P90TimeToMerge:          p90,
		MedianTimeToFirstReview: rmed,
		P90TimeToFirstReview:    rp90,
		ActiveDays:              len(u.dailyHits),
		DailyActivity:           u.dailyHits,
		Languages:               u.languages,
		TopRepos:                tops,
	}
}

// percentiles returns (median, p90). The median uses the conventional
// definition (average of the two middle values for even N) so a
// non-statistician reading the report gets the same answer Excel's
// MEDIAN() would give. p90 uses nearest-rank so it is always an
// actually-observed duration ("10% of PRs took at least X"), never
// an interpolated value.
//
// Zero samples -> (0, 0). Single sample -> (s, s).
func percentiles(d []time.Duration) (med, p90 time.Duration) {
	if len(d) == 0 {
		return 0, 0
	}
	sorted := append([]time.Duration(nil), d...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return medianAvg(sorted), nearestRank(sorted, 90)
}

func medianAvg(sorted []time.Duration) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// nearestRank: index = ceil(p/100 * N) - 1, clamped to [0, N-1].
func nearestRank(sorted []time.Duration, p int) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	idx := int(math.Ceil(float64(p)/100*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return sorted[idx]
}

// buildTimeline partitions the window into 7-day buckets and counts
// commits, merged PRs, reviews, and lines changed per bucket. It re-walks
// the raw data (a redundancy with the main analysis, but deliberate:
// keeps the userAcc from carrying per-bucket state unrelated to the
// final report).
func buildTimeline(raw RawData, memberSet map[string]gh.User) []TimelineBucket {
	from := raw.From.UTC()
	to := raw.To.UTC()
	days := int(to.Sub(from).Hours() / 24)
	n := (days + 6) / 7
	if n == 0 {
		return nil
	}
	buckets := make([]TimelineBucket, n)
	for i := range buckets {
		buckets[i].WeekStart = from.AddDate(0, 0, 7*i)
	}

	bucketIdx := func(t time.Time) int {
		return int(t.UTC().Sub(from).Hours()) / (24 * 7)
	}

	// Distinct-devs per bucket.
	devs := make([]map[string]struct{}, n)
	for i := range devs {
		devs[i] = map[string]struct{}{}
	}

	touch := func(idx int, login string) {
		if idx < 0 || idx >= n || login == "" {
			return
		}
		devs[idx][login] = struct{}{}
	}

	// Commits.
	for _, cs := range raw.CommitsByRepo {
		for _, c := range cs {
			t := c.CommittedAt.UTC()
			if t.Before(from) || !t.Before(to) {
				continue
			}
			idx := bucketIdx(t)
			buckets[idx].Commits++
			if isActiveCandidate(memberSet, c.Author) {
				touch(idx, c.Author)
			}
		}
	}

	// PRs and reviews.
	for _, prs := range raw.PRsByRepo {
		for _, pr := range prs {
			// PR merged count + author attribution.
			if pr.State == gh.PRStateMerged && !pr.MergedAt.IsZero() {
				t := pr.MergedAt.UTC()
				if !t.Before(from) && t.Before(to) {
					idx := bucketIdx(t)
					buckets[idx].PRsMerged++
					buckets[idx].LinesAdded += pr.Additions
					buckets[idx].LinesRemoved += pr.Deletions
					if isActiveCandidate(memberSet, pr.Author) {
						touch(idx, pr.Author)
					}
				}
			}

			// Review events: count each distinct reviewer once per PR.
			// Timestamp is FirstReviewAt (earliest review on the PR) —
			// an approximation (individual review timestamps aren't
			// fetched without dramatically heavier queries).
			if !pr.FirstReviewAt.IsZero() {
				t := pr.FirstReviewAt.UTC()
				if !t.Before(from) && t.Before(to) {
					idx := bucketIdx(t)
					for _, reviewer := range pr.ReviewersByLogin {
						if reviewer == pr.Author {
							continue
						}
						if isActiveCandidate(memberSet, reviewer) {
							buckets[idx].Reviews++
							touch(idx, reviewer)
						}
					}
				}
			}
		}
	}

	for i := range buckets {
		buckets[i].ActiveDevs = len(devs[i])
	}
	return buckets
}
