package main

import (
	"context"
	"fmt"
	"io"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/martindekov/drover/internal/agent"
	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/hop"
	"github.com/martindekov/drover/internal/reconcile"
)

// newReconcileCmd builds "drover reconcile": discover, decide, then execute
// each action (clone, edit, validate, push, open PR). With --dry-run, or with
// --fixture (mock repositories have no git remotes), it prints the plan and the
// diffs and pushes nothing.
func newReconcileCmd(opts *globalOpts) *cobra.Command {
	var (
		interval    time.Duration
		maxAttempts int
		runnerName  string
		identity    string
	)
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Run one idempotent pass over all enrolled repositories",
		Long: `Discovers the enrolled repositories, release events and in-flight Drover PRs,
decides what is outstanding and executes it: for each hop it clones the target,
runs the runbook preconditions, lets the runner edit, runs the gates, checks the
protected paths, then pushes a branch and opens or updates the PR.

With --dry-run everything runs except the push, and the diff is printed. With
--fixture only the plan is printed, because mock repositories are not git
remotes.

With --interval it repeats until interrupted, which is how it runs locally.

Which release events may start work is decided by position, not by time: the
newest event whose chain already started is the cursor, and only it and later
events open hops. On a first run (no chain started yet) only the newest event
starts, so old history is not replayed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			client, err := connect(ctx, opts)
			if err != nil {
				return &exitError{code: exitFailure, msg: "drover reconcile: " + err.Error()}
			}
			executor, err := newExecutor(client, opts, runnerName, identity)
			if err != nil {
				return &exitError{code: exitUsage, msg: "drover reconcile: " + err.Error()}
			}
			for {
				config := reconcile.Config{MaxAttempts: maxAttempts}
				if err := runPass(ctx, client, executor, config, cmd.OutOrStdout()); err != nil {
					return &exitError{code: exitFailure, msg: "drover reconcile: " + err.Error()}
				}
				if interval <= 0 {
					return nil
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(interval):
				}
			}
		},
	}
	cmd.Flags().DurationVar(&interval, "interval", 0, "repeat every interval until interrupted (0 = run once)")
	cmd.Flags().IntVar(&maxAttempts, "max-attempts", reconcile.DefaultMaxAttempts, "repair attempts (conflicts, failed gates) before escalating to a human")
	cmd.Flags().StringVar(&runnerName, "runner", "scripted", "who edits the target: scripted (the DESIGN.md Section 16 edit, no model)")
	cmd.Flags().StringVar(&identity, "identity", hop.DefaultIdentity, `author and sign-off of Drover commits, "Name <email>"; avoid <name>@users.noreply.github.com, which GitHub links to that user`)
	return cmd
}

// newExecutor wires the hop executor. With --fixture it returns nil: there is
// nothing to clone, so only the plan is printed.
func newExecutor(client gh.Client, opts *globalOpts, runnerName, identity string) (*hop.Executor, error) {
	if opts.fixture != "" {
		return nil, nil
	}
	if runnerName != "scripted" {
		return nil, fmt.Errorf("unknown --runner %q (only \"scripted\" exists so far)", runnerName)
	}
	token, err := gh.Token()
	if err != nil {
		return nil, err
	}
	return &hop.Executor{Client: client, Runner: agent.ScriptedRunner{}, Token: token, Identity: identity, DryRun: opts.dryRun}, nil
}

// runPass discovers, decides and executes once. A failing action is reported
// and the rest still run; the pass then fails so the exit code shows it.
func runPass(ctx context.Context, client gh.Client, executor *hop.Executor, config reconcile.Config, out io.Writer) error {
	observed, err := discover.Discover(ctx, client, discover.Options{})
	if err != nil {
		return err
	}
	actions := reconcile.Reconcile(observed, config)
	if executor == nil {
		fmt.Fprintf(out, "Plan (%d actions; not executed with --fixture)\n", len(actions))
		for _, action := range actions {
			fmt.Fprintf(out, "  %s\n", action)
		}
		return nil
	}

	fmt.Fprintf(out, "Plan (%d actions)\n", len(actions))
	failures := 0
	for _, action := range actions {
		fmt.Fprintf(out, "  %s\n", action)
		outcome, err := executor.Execute(ctx, action)
		if err != nil {
			failures++
			fmt.Fprintf(out, "      -> error: %v\n", err)
			continue
		}
		if outcome.Status == hop.Skipped {
			continue
		}
		fmt.Fprintf(out, "      -> %s%s\n", outcome.Status, joinNonEmpty(": ", outcome.Reason))
		if outcome.PRURL != "" {
			fmt.Fprintf(out, "         %s\n", outcome.PRURL)
		}
		if outcome.Diff != "" {
			fmt.Fprintf(out, "%s\n", indent(outcome.Diff, "         | "))
		}
	}
	if failures > 0 {
		return fmt.Errorf("%d of %d actions failed", failures, len(actions))
	}
	return nil
}

func joinNonEmpty(prefix, text string) string {
	if text == "" {
		return ""
	}
	return prefix + text
}

func indent(text, prefix string) string {
	return prefix + strings.ReplaceAll(text, "\n", "\n"+prefix)
}
