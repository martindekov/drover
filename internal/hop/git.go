package hop

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// git runs the git command line. Credentials travel in environment variables
// (GIT_CONFIG_*), not arguments, so they do not show up in a process list.
type git struct {
	token    string
	identity identity
}

// identity is the commit author and committer.
type identity struct{ name, email string }

// parseIdentity splits "Name <email>".
func parseIdentity(text string) (identity, error) {
	name, rest, found := strings.Cut(text, " <")
	email, closed := strings.CutSuffix(rest, ">")
	if !found || !closed || name == "" || email == "" {
		return identity{}, fmt.Errorf("identity %q is not in the form \"Name <email>\"", text)
	}
	return identity{name: name, email: email}, nil
}

func (tool git) environment() []string {
	environment := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME="+tool.identity.name, "GIT_AUTHOR_EMAIL="+tool.identity.email,
		"GIT_COMMITTER_NAME="+tool.identity.name, "GIT_COMMITTER_EMAIL="+tool.identity.email,
	)
	if tool.token != "" {
		header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+tool.token))
		environment = append(environment, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraheader", "GIT_CONFIG_VALUE_0="+header)
	}
	return environment
}

// run executes git in dir and returns its trimmed output. The error carries
// the output, which never contains the token.
func (tool git) run(ctx context.Context, dir string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", arguments...)
	command.Dir = dir
	command.Env = tool.environment()
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", arguments[0], err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}
