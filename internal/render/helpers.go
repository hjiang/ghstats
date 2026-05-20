package render

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/hjiang/ghstats/internal/analyzer"
)

// commas formats an integer with thousands separators.
func commas(n int) string {
	s := fmt.Sprintf("%d", n)
	sign := ""
	if n < 0 {
		sign, s = "-", s[1:]
	}
	if len(s) <= 3 {
		return sign + s
	}
	first := len(s) % 3
	if first == 0 {
		first = 3
	}
	parts := []string{s[:first]}
	for i := first; i < len(s); i += 3 {
		parts = append(parts, s[i:i+3])
	}
	return sign + strings.Join(parts, ",")
}

// humanDuration renders durations as e.g. "2d 3h", "5h 10m", "—" for zero.
func humanDuration(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	mins := int(d / time.Minute)

	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, mins)
	default:
		return fmt.Sprintf("%dm", mins)
	}
}

func sortedLangs(m map[string]int64) []langSlice {
	if len(m) == 0 {
		return nil
	}
	var total int64
	for _, v := range m {
		total += v
	}
	out := make([]langSlice, 0, len(m))
	for k, v := range m {
		pct := 0.0
		if total > 0 {
			pct = float64(v) / float64(total) * 100
		}
		out = append(out, langSlice{Lang: k, Bytes: v, Percent: pct})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Lang < out[j].Lang
	})
	return out
}

// --- SVG generators --------------------------------------------------

var pieColors = []string{
	"#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6",
	"#ec4899", "#14b8a6", "#f97316", "#6366f1", "#84cc16",
}

// pieSVG renders a simple SVG pie chart from sorted language slices.
// Empty input yields an empty string (template caller can wrap a placeholder).
func pieSVG(langs []langSlice) string {
	if len(langs) == 0 {
		return ""
	}
	const r = 90
	const cx, cy = 100, 100
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 200 200" width="200" height="200" role="img" aria-label="Language breakdown">`)

	start := -math.Pi / 2 // start at top
	for i, ls := range langs {
		frac := ls.Percent / 100
		if frac <= 0 {
			continue
		}
		end := start + frac*2*math.Pi
		large := 0
		if end-start > math.Pi {
			large = 1
		}
		x1 := cx + r*math.Cos(start)
		y1 := cy + r*math.Sin(start)
		x2 := cx + r*math.Cos(end)
		y2 := cy + r*math.Sin(end)
		color := pieColors[i%len(pieColors)]
		// Single-slice pie (one language at 100%) needs a full circle path.
		if frac >= 0.999 {
			fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d" fill="%s"><title>%s %.1f%%</title></circle>`,
				cx, cy, r, color, ls.Lang, ls.Percent)
		} else {
			fmt.Fprintf(&b,
				`<path d="M%d,%d L%.2f,%.2f A%d,%d 0 %d 1 %.2f,%.2f Z" fill="%s"><title>%s %.1f%%</title></path>`,
				cx, cy, x1, y1, r, r, large, x2, y2, color, ls.Lang, ls.Percent)
		}
		start = end
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// heatmapSVG renders a GitHub-style daily-activity heatmap over the
// [from, to) window. Each cell is one UTC day. The grid is laid out as
// 7 rows (Sun..Sat) × ceil(days/7) columns.
func heatmapSVG(daily map[string]int, from, to time.Time) string {
	const cell = 11
	const gap = 2
	const step = cell + gap

	// Snap "from" back to the previous Sunday so columns align by week.
	from = from.UTC().Truncate(24 * time.Hour)
	to = to.UTC().Truncate(24 * time.Hour)
	offset := int(from.Weekday()) // 0=Sun..6=Sat
	gridStart := from.AddDate(0, 0, -offset)

	totalDays := int(to.Sub(gridStart).Hours()/24) + 1
	cols := (totalDays + 6) / 7
	width := cols*step + gap
	height := 7*step + gap

	max := 0
	for _, v := range daily {
		if v > max {
			max = v
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="Daily activity">`,
		width, height, width, height)
	for i := 0; i < totalDays; i++ {
		d := gridStart.AddDate(0, 0, i)
		if d.Before(from) || !d.Before(to) {
			continue
		}
		col := i / 7
		row := i % 7
		count := daily[d.Format("2006-01-02")]
		x := col*step + gap
		y := row*step + gap
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="%s" rx="2"><title>%s: %d</title></rect>`,
			x, y, cell, cell, heatColor(count, max), d.Format("2006-01-02"), count)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// heatColor returns a green-scale fill based on the count relative to max.
// 0 contributions → a neutral grey so empty days are visible.
// lineChartSVG renders a multi-series line chart from the timeline buckets.
// Series: blue = commits, green = merged PRs, orange = reviews.
func lineChartSVG(timeline []analyzer.TimelineBucket) string {
	if len(timeline) == 0 {
		return ""
	}
	const (
		padLeft  = 50
		padRight = 20
		padTop   = 20
		padBot   = 30
		width    = 720
		height   = 240
	)
	plotW := float64(width - padLeft - padRight)
	plotH := float64(height - padTop - padBot)

	maxVal := 1
	for _, b := range timeline {
		for _, v := range []int{b.Commits, b.PRsMerged, b.Reviews} {
			if v > maxVal {
				maxVal = v
			}
		}
	}
	step := yAxisStep(maxVal)

	yTick := func(v int) float64 {
		return float64(padTop) + plotH*(1-float64(v)/float64(maxVal))
	}
	xTick := func(i int) float64 {
		return float64(padLeft) + plotW*float64(i)/float64(len(timeline)-1)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %d %d" width="100%%" height="%d" role="img" aria-label="Weekly activity">`,
		width, height, height)

	// Grid lines + Y labels.
	b.WriteString(`<g stroke="#e1e4e8" stroke-width="1">`)
	for v := 0; v <= maxVal; v += step {
		y := yTick(v)
		fmt.Fprintf(&b, `<line x1="%d" y1="%.2f" x2="%d" y2="%.2f"/>`,
			padLeft, y, width-padRight, y)
		if v > 0 {
			fmt.Fprintf(&b, `<text x="%d" y="%.2f" fill="#57606a" font-size="10" text-anchor="end">%d</text>`,
				padLeft-6, y+3, v)
		}
	}
	b.WriteString(`</g>`)

	// X-axis labels: month on top, year on separate row at boundaries.
	b.WriteString(`<g fill="#57606a" font-size="10" text-anchor="middle">`)
	var lastYear int
	first := true
	for i := 0; i < len(timeline); i++ {
		if i > 0 && timeline[i].WeekStart.Month() == timeline[i-1].WeekStart.Month() {
			continue
		}
		cur := timeline[i].WeekStart
		m := int(cur.Month())
		y := cur.Year()
		x := xTick(i)
		fmt.Fprintf(&b, `<text x="%.2f" y="%d">%d</text>`, x, height-14, m)
		if first || y != lastYear {
			fmt.Fprintf(&b, `<text x="%.2f" y="%d" font-size="9">'%02d</text>`, x, height-2, y%100)
			lastYear = y
		}
		first = false
	}
	b.WriteString(`</g>`)

	// Lines.
	series := []struct {
		vals  func(analyzer.TimelineBucket) int
		color string
		label string
	}{
		{func(b analyzer.TimelineBucket) int { return b.Commits }, "#3b82f6", "Commits"},
		{func(b analyzer.TimelineBucket) int { return b.PRsMerged }, "#10b981", "PRs Merged"},
		{func(b analyzer.TimelineBucket) int { return b.Reviews }, "#f59e0b", "Reviews"},
	}

	for _, s := range series {
		b.WriteString(`<polyline fill="none" stroke="`)
		b.WriteString(s.color)
		b.WriteString(`" stroke-width="2" stroke-linejoin="round" points="`)
		for i, bu := range timeline {
			if i > 0 {
				b.WriteByte(' ')
			}
			fmt.Fprintf(&b, "%.2f,%.2f", xTick(i), yTick(s.vals(bu)))
		}
		b.WriteString(`"><title>`)
		b.WriteString(s.label)
		b.WriteString(`</title></polyline>`)
	}

	b.WriteString(`</svg>`)
	return b.String()
}

// yAxisStep returns a human-friendly tick interval (~5 ticks).
func yAxisStep(max int) int {
	switch {
	case max <= 5:
		return 1
	case max <= 10:
		return 2
	case max <= 20:
		return 5
	case max <= 50:
		return 10
	case max <= 100:
		return 20
	case max <= 200:
		return 50
	case max <= 500:
		return 100
	case max <= 1000:
		return 200
	case max <= 2000:
		return 500
	case max <= 5000:
		return 1000
	case max <= 10000:
		return 2000
	default:
		return 5000
	}
}

// yAxisStepCoarse returns a tick interval with fewer labels (~3 ticks).
func yAxisStepCoarse(max int) int {
	switch {
	case max <= 10:
		return 5
	case max <= 20:
		return 10
	case max <= 50:
		return 20
	case max <= 100:
		return 50
	case max <= 200:
		return 100
	case max <= 500:
		return 200
	case max <= 1000:
		return 500
	case max <= 2000:
		return 1000
	case max <= 5000:
		return 2000
	case max <= 10000:
		return 5000
	case max <= 20000:
		return 10000
	case max <= 50000:
		return 20000
	case max <= 100000:
		return 50000
	default:
		return 100000
	}
}

func heatColor(count, max int) string {
	if count == 0 {
		return "#ebedf0"
	}
	switch {
	case max == 0:
		return "#ebedf0"
	case count >= int(math.Ceil(float64(max)*0.75)):
		return "#216e39"
	case count >= int(math.Ceil(float64(max)*0.5)):
		return "#30a14e"
	case count >= int(math.Ceil(float64(max)*0.25)):
		return "#40c463"
	default:
		return "#9be9a8"
	}
}

// linesLineChartSVG renders a multi-series line chart for weekly lines
// changed. Series: green = added, red = removed, blue = total.
func linesLineChartSVG(timeline []analyzer.TimelineBucket) string {
	if len(timeline) == 0 {
		return ""
	}
	const (
		padLeft  = 70
		padRight = 20
		padTop   = 20
		padBot   = 30
		width    = 720
		height   = 240
	)
	plotW := float64(width - padLeft - padRight)
	plotH := float64(height - padTop - padBot)

	maxVal := 1
	for _, b := range timeline {
		total := b.LinesAdded + b.LinesRemoved
		for _, v := range []int{b.LinesAdded, b.LinesRemoved, total} {
			if v > maxVal {
				maxVal = v
			}
		}
	}
	step := yAxisStepCoarse(maxVal)

	yTick := func(v int) float64 {
		return float64(padTop) + plotH*(1-float64(v)/float64(maxVal))
	}
	xTick := func(i int) float64 {
		return float64(padLeft) + plotW*float64(i)/float64(len(timeline)-1)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %d %d" width="100%%" height="%d" role="img" aria-label="Weekly lines changed">`,
		width, height, height)

	// Grid lines + Y labels.
	b.WriteString(`<g stroke="#e1e4e8" stroke-width="1">`)
	for v := 0; v <= maxVal; v += step {
		y := yTick(v)
		fmt.Fprintf(&b, `<line x1="%d" y1="%.2f" x2="%d" y2="%.2f"/>`,
			padLeft, y, width-padRight, y)
		if v > 0 {
			fmt.Fprintf(&b, `<text x="%d" y="%.2f" fill="#57606a" font-size="10" text-anchor="end">%d</text>`,
				padLeft-6, y+3, v)
		}
	}
	b.WriteString(`</g>`)

	// X-axis labels: month on top, year on separate row at boundaries.
	b.WriteString(`<g fill="#57606a" font-size="10" text-anchor="middle">`)
	var lastYear int
	first := true
	for i := 0; i < len(timeline); i++ {
		if i > 0 && timeline[i].WeekStart.Month() == timeline[i-1].WeekStart.Month() {
			continue
		}
		cur := timeline[i].WeekStart
		m := int(cur.Month())
		y := cur.Year()
		x := xTick(i)
		fmt.Fprintf(&b, `<text x="%.2f" y="%d">%d</text>`, x, height-14, m)
		if first || y != lastYear {
			fmt.Fprintf(&b, `<text x="%.2f" y="%d" font-size="9">'%02d</text>`, x, height-2, y%100)
			lastYear = y
		}
		first = false
	}
	b.WriteString(`</g>`)

	// Lines — total first (behind), then removed and added on top.
	type series struct {
		vals  func(analyzer.TimelineBucket) int
		color string
		label string
	}
	for _, s := range []series{
		{func(b analyzer.TimelineBucket) int { return b.LinesAdded + b.LinesRemoved }, "#3b82f6", "Total"},
		{func(b analyzer.TimelineBucket) int { return b.LinesRemoved }, "#ef4444", "Removed"},
		{func(b analyzer.TimelineBucket) int { return b.LinesAdded }, "#10b981", "Added"},
	} {
		b.WriteString(`<polyline fill="none" stroke="`)
		b.WriteString(s.color)
		b.WriteString(`" stroke-width="2" stroke-linejoin="round" points="`)
		for i, bu := range timeline {
			if i > 0 {
				b.WriteByte(' ')
			}
			fmt.Fprintf(&b, "%.2f,%.2f", xTick(i), yTick(s.vals(bu)))
		}
		b.WriteString(`"><title>`)
		b.WriteString(s.label)
		b.WriteString(`</title></polyline>`)
	}

	b.WriteString(`</svg>`)
	return b.String()
}
