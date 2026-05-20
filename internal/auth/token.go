// Package auth resolves a GitHub API token from one of several sources.
//
// Priority: explicit --token flag > GITHUB_TOKEN env var > `gh auth token`.
//
// The package is structured so production wires real os.Getenv and exec
// helpers in main, while tests inject fakes via the Resolver fields.
package auth

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Resolver is a token-source. Set the fields you want; nil functions
// are treated as "no source." In production, Default() returns a
// Resolver with the real os.Getenv and `gh auth token` wired in.
type Resolver struct {
	Flag   string                  // value of --token, or ""
	Env    func(key string) string // typically os.Getenv
	GHAuth func() (string, error)  // typically GHAuthToken
}

// Default returns a Resolver wired to the real environment.
func Default(flag string) Resolver {
	return Resolver{Flag: flag, Env: os.Getenv, GHAuth: GHAuthToken}
}

// Resolve walks the priority list. Returns the first non-empty token
// (with whitespace trimmed), or an error if none is available.
func (r Resolver) Resolve() (string, error) {
	if t := strings.TrimSpace(r.Flag); t != "" {
		return t, nil
	}
	if r.Env != nil {
		if t := strings.TrimSpace(r.Env("GITHUB_TOKEN")); t != "" {
			return t, nil
		}
	}
	if r.GHAuth != nil {
		t, err := r.GHAuth()
		if err == nil {
			if t = strings.TrimSpace(t); t != "" {
				return t, nil
			}
		}
	}
	return "", fmt.Errorf("no GitHub token: pass --token, set GITHUB_TOKEN, or run `gh auth login`")
}

// GHAuthToken shells out to `gh auth token`. Returns the trimmed token
// or an error if gh is missing or not logged in.
func GHAuthToken() (string, error) {
	out, err := exec.Command("gh", "auth", "token").Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
