package gh

import (
	"testing"
)

func TestTokenFromEnvironment(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "env-token")

	token, err := Token()

	if err != nil || token != "env-token" {
		t.Fatalf("got (%q, %v)", token, err)
	}
}

func TestTokenMissing(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_CONFIG_DIR", t.TempDir()) // no gh config
	t.Setenv("PATH", t.TempDir())          // no gh binary for the keyring lookup

	if token, err := Token(); err == nil || token != "" {
		t.Fatalf("got (%q, %v), want an error", token, err)
	}
}

func TestRepoFromURL(t *testing.T) {
	owner, name, ok := repoFromURL("https://api.github.com/repos/org/repo-a")
	if !ok || owner != "org" || name != "repo-a" {
		t.Fatalf("got %q %q %v", owner, name, ok)
	}
	if _, _, ok := repoFromURL("https://example.com/x"); ok {
		t.Fatal("expected failure")
	}
}
