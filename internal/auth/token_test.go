package auth_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hjiang/ghstats/internal/auth"
)

func TestResolveToken_FlagWins(t *testing.T) {
	t.Parallel()
	r := auth.Resolver{
		Flag:   "from-flag",
		Env:    func(string) string { return "from-env" },
		GHAuth: func() (string, error) { return "from-gh", nil },
	}
	got, err := r.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got != "from-flag" {
		t.Fatalf("got %q, want from-flag", got)
	}
}

func TestResolveToken_EnvBeatsGH(t *testing.T) {
	t.Parallel()
	r := auth.Resolver{
		Env: func(k string) string {
			if k == "GITHUB_TOKEN" {
				return "env-token"
			}
			return ""
		},
		GHAuth: func() (string, error) { return "from-gh", nil },
	}
	got, err := r.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got != "env-token" {
		t.Fatalf("got %q, want env-token", got)
	}
}

func TestResolveToken_FallsBackToGH(t *testing.T) {
	t.Parallel()
	r := auth.Resolver{
		Env:    func(string) string { return "" },
		GHAuth: func() (string, error) { return "gh-token", nil },
	}
	got, err := r.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got != "gh-token" {
		t.Fatalf("got %q, want gh-token", got)
	}
}

func TestResolveToken_AllEmptyIsError(t *testing.T) {
	t.Parallel()
	wantErr := errors.New("gh auth not logged in")
	r := auth.Resolver{
		Env:    func(string) string { return "" },
		GHAuth: func() (string, error) { return "", wantErr },
	}
	_, err := r.Resolve()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "no GitHub token") {
		t.Fatalf("err = %v, want contains 'no GitHub token'", err)
	}
}

func TestResolveToken_WhitespaceStripped(t *testing.T) {
	t.Parallel()
	r := auth.Resolver{
		GHAuth: func() (string, error) { return "  tok\n", nil },
		Env:    func(string) string { return "" },
	}
	got, err := r.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got != "tok" {
		t.Fatalf("got %q, want %q", got, "tok")
	}
}
