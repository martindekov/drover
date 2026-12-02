package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/gh/fake"
)

// connect returns the GitHub client for a command. With --fixture it is an
// in-memory fake built from a directory of mock repositories, so everything
// can be tried offline. Otherwise it is the real API: the token comes from
// gh.Token (the only place credentials are looked up) and --owner scopes every
// search.
func connect(ctx context.Context, opts *globalOpts) (gh.Client, error) {
	if opts.fixture != "" {
		return fake.LoadFixture(opts.fixture, opts.scenario)
	}
	if len(opts.owners) == 0 {
		return nil, errors.New("--owner is required (a user or organisation to search), or use --fixture <dir>")
	}
	token, err := gh.Token()
	if err != nil {
		return nil, err
	}
	client, err := gh.NewGitHub(token, opts.owners)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	return client, nil
}
