package main

import (
	"context"
	"fmt"
	"io"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/martindekov/drover/internal/discover"
	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/reconcile"
)

// newReconcileCmd builds "drover reconcile". For now it only prints the plan:
// executing actions (clone, edit, push, open PR) arrives with the hop
// milestone, so every run is effectively a dry run.
func newReconcileCmd(opts *globalOpts) *cobra.Command {
	var (
		interval    time.Duration
		maxAttempts int
	)
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Run one idempotent pass over all enrolled repositories",
		Long: `Discovers the enrolled repositories, release events and in-flight Drover PRs,
decides what is outstanding and prints the plan. Nothing is executed yet
(that arrives with the hop milestone), so a pass changes nothing.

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
			for {
				config := reconcile.Config{MaxAttempts: maxAttempts}
				if err := printPlan(ctx, client, config, cmd.OutOrStdout()); err != nil {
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
	return cmd
}

func printPlan(ctx context.Context, client gh.Client, config reconcile.Config, out io.Writer) error {
	observed, err := discover.Discover(ctx, client, discover.Options{})
	if err != nil {
		return err
	}
	actions := reconcile.Reconcile(observed, config)
	fmt.Fprintf(out, "Plan (%d actions; not executed, hop execution is not built yet)\n", len(actions))
	for _, action := range actions {
		fmt.Fprintf(out, "  %s\n", action)
	}
	return nil
}
