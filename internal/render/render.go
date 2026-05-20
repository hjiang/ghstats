// Package render turns an analyzer.Report into a directory of HTML
// files. No I/O outside the provided output directory; no network.
//
// Output layout:
//
//	out/
//	  index.html
//	  users/<login>.html
//	  assets/style.css
package render

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/hjiang/ghstats/internal/analyzer"
)

//go:embed templates/*.tmpl
var templatesFS embed.FS

//go:embed assets/*
var assetsFS embed.FS

// Render writes the report into outDir. The directory is created if
// missing; existing files with the same names are overwritten.
func Render(rep analyzer.Report, outDir string) error {
	if err := os.MkdirAll(filepath.Join(outDir, "users"), 0o755); err != nil {
		return err
	}
	if err := copyAssets(filepath.Join(outDir, "assets")); err != nil {
		return err
	}

	tmpl, err := template.New("").Funcs(funcs).ParseFS(templatesFS, "templates/*.tmpl")
	if err != nil {
		return err
	}

	indexVM := buildIndexVM(rep)
	if err := writeTmpl(tmpl, "index.tmpl", filepath.Join(outDir, "index.html"), indexVM); err != nil {
		return err
	}
	for _, u := range rep.Users {
		vm := buildUserVM(rep, u)
		out := filepath.Join(outDir, "users", u.Login+".html")
		if err := writeTmpl(tmpl, "user.tmpl", out, vm); err != nil {
			return err
		}
	}
	return nil
}

func writeTmpl(tmpl *template.Template, name, path string, data any) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return tmpl.ExecuteTemplate(f, name, data)
}

func copyAssets(dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := fs.ReadDir(assetsFS, "assets")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		src, err := assetsFS.Open(filepath.Join("assets", e.Name()))
		if err != nil {
			return err
		}
		out, err := os.Create(filepath.Join(dst, e.Name()))
		if err != nil {
			src.Close()
			return err
		}
		_, copyErr := io.Copy(out, src)
		src.Close()
		out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

// --- View models -----------------------------------------------------

type indexVM struct {
	Org              string
	From, To         string
	Totals           analyzer.Totals
	Users            []userRow
	Repos            []analyzer.RepoSummary
	LanguagesSorted  []langSlice
	LanguagePieSVG   template.HTML
	TimelineSVG      template.HTML
	LinesTimelineSVG template.HTML
}

type userRow struct {
	Login   string
	URL     string
	Commits int
	PRs     int
	Reviews int
	Active  int
}

type userVM struct {
	Org           string
	From, To      string
	U             analyzer.UserReport
	TTM, TTMP90   string
	TTFR, TTFRP90 string
	LangsSorted   []langSlice
	LangPieSVG    template.HTML
	HeatmapSVG    template.HTML
	TopRepos      []analyzer.RepoContribution
}

type langSlice struct {
	Lang    string
	Bytes   int64
	Percent float64
}

func buildIndexVM(rep analyzer.Report) indexVM {
	rows := make([]userRow, 0, len(rep.Users))
	for _, u := range rep.Users {
		rows = append(rows, userRow{
			Login:   u.Login,
			URL:     "users/" + u.Login + ".html",
			Commits: u.Commits,
			PRs:     u.PRsOpened,
			Reviews: u.ReviewsSubmitted,
			Active:  u.ActiveDays,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		// Sort by total activity desc, ties by login asc.
		ai := rows[i].Commits + rows[i].PRs + rows[i].Reviews
		aj := rows[j].Commits + rows[j].PRs + rows[j].Reviews
		if ai != aj {
			return ai > aj
		}
		return rows[i].Login < rows[j].Login
	})
	langs := sortedLangs(rep.Totals.Languages)
	return indexVM{
		Org:              rep.Org,
		From:             rep.From.UTC().Format("2006-01-02"),
		To:               rep.To.UTC().Format("2006-01-02"),
		Totals:           rep.Totals,
		Users:            rows,
		Repos:            rep.Repos,
		LanguagesSorted:  langs,
		LanguagePieSVG:   template.HTML(pieSVG(langs)),
		TimelineSVG:      template.HTML(lineChartSVG(rep.Timeline)),
		LinesTimelineSVG: template.HTML(linesLineChartSVG(rep.Timeline)),
	}
}

func buildUserVM(rep analyzer.Report, u analyzer.UserReport) userVM {
	langs := sortedLangs(u.Languages)
	return userVM{
		Org:         rep.Org,
		From:        rep.From.UTC().Format("2006-01-02"),
		To:          rep.To.UTC().Format("2006-01-02"),
		U:           u,
		TTM:         humanDuration(u.MedianTimeToMerge),
		TTMP90:      humanDuration(u.P90TimeToMerge),
		TTFR:        humanDuration(u.MedianTimeToFirstReview),
		TTFRP90:     humanDuration(u.P90TimeToFirstReview),
		LangsSorted: langs,
		LangPieSVG:  template.HTML(pieSVG(langs)),
		HeatmapSVG:  template.HTML(heatmapSVG(u.DailyActivity, rep.From, rep.To)),
		TopRepos:    u.TopRepos,
	}
}

// --- Template funcs --------------------------------------------------

var funcs = template.FuncMap{
	"commas": commas,
	"pct":    func(f float64) string { return fmt.Sprintf("%.1f%%", f) },
}
