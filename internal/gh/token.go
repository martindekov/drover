package gh

import (
	"errors"

	"github.com/cli/go-gh/v2/pkg/auth"
)

// Token returns the GitHub credential. This is the only place in Drover that
// looks for one. It uses the GitHub CLI's own lookup: GH_TOKEN or GITHUB_TOKEN,
// then gh's config file, then the system keyring (through `gh auth token`).
// The value must never be logged and never reach the agent process.
func Token() (string, error) {
	token, _ := auth.TokenForHost("github.com")
	if token == "" {
		return "", errors.New("no GitHub token: set GITHUB_TOKEN or run `gh auth login`")
	}
	return token, nil
}
