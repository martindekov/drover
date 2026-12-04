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
		runnerOpts  runnerOptions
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
			executor, err := newExecutor(client, opts, runnerOpts)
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
	runnerOpts.addFlags(cmd)
	return cmd
}

// runnerOptions are the flags that decide who edits the target and how Drover
// commits; "drover reconcile" and "drover release" share them.
type runnerOptions struct {
	name, identity, model string
	budget                float64
	noSandbox             bool
}

func (runnerOpts *runnerOptions) addFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&runnerOpts.name, "runner", "scripted", "who edits the target: scripted (the DESIGN.md Section 16 edit, no model) or claude (Claude Code, headless)")
	cmd.Flags().StringVar(&runnerOpts.model, "model", "sonnet", "model for --runner claude")
	cmd.Flags().Float64Var(&runnerOpts.budget, "budget", 2, "most dollars one agent run may spend with --runner claude")
	cmd.Flags().BoolVar(&runnerOpts.noSandbox, "no-sandbox", false, "run the claude runner with your full file access instead of inside bubblewrap")
	cmd.Flags().StringVar(&runnerOpts.identity, "identity", hop.DefaultIdentity, `author and sign-off of Drover commits, "Name <email>"; avoid <name>@users.noreply.github.com, which GitHub links to that user`)
}

func (runnerOpts runnerOptions) runner() (agent.Runner, error) {
	switch runnerOpts.name {
	case "scripted":
		return agent.ScriptedRunner{}, nil
	case "claude":
		return agent.SubprocessRunner{Model: runnerOpts.model, MaxBudgetUSD: runnerOpts.budget, NoSandbox: runnerOpts.noSandbox}, nil
	}
	return nil, fmt.Errorf("unknown --runner %q (scripted or claude)", runnerOpts.name)
}

// newExecutor wires the hop executor. With --fixture it returns nil: there is
// nothing to clone, so only the plan is printed.
func newExecutor(client gh.Client, opts *globalOpts, runnerOpts runnerOptions) (*hop.Executor, error) {
	runner, err := runnerOpts.runner()
	if err != nil {
		return nil, err
	}
	if opts.fixture != "" {
		return nil, nil
	}
	token, err := gh.Token()
	if err != nil {
		return nil, err
	}
	return &hop.Executor{Client: client, Runner: runner, Token: token, Identity: runnerOpts.identity, DryRun: opts.dryRun}, nil
}

// runPass discovers, decides and executes once. A failing action is reported
// and the rest still run; the pass then fails so the exit code shows it.
func runPass(ctx context.Context, client gh.Client, executor *hop.Executor, config reconcile.Config, out io.Writer) error {
	observed, err := discover.Discover(ctx, client, discover.Options{})
	if err != nil {
		return err
	}
	return execute(ctx, executor, reconcile.Reconcile(observed, config), out)
}

// execute prints the plan and runs each action. A failing action is reported
// and the rest still run; the result is an error so the exit code shows it.
// A nil executor (--fixture) prints the plan only.
func execute(ctx context.Context, executor *hop.Executor, actions []reconcile.Action, out io.Writer) error {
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
