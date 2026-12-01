package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/martindekov/drover/internal/contract"
)

// newContractCmd builds "drover contract" and its subcommands.
func newContractCmd() *cobra.Command {
	contractCmd := &cobra.Command{
		Use:   "contract",
		Short: "Work with a repository's release.md and runbook.md contracts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_ = cmd.Help()
			return &exitError{code: exitUsage}
		},
	}
	contractCmd.AddCommand(&cobra.Command{
		Use:   "check <repo-dir>",
		Short: "Validate a repository's .github/drover/ contract files",
		Long: `Parses and validates <repo-dir>/.github/drover/release.md and runbook.md and
prints what Drover would read from them. Exit codes: 0 valid, 1 invalid or no
contract files found, 2 usage error.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !checkRepo(args[0], cmd.OutOrStdout(), cmd.ErrOrStderr()) {
				return &exitError{code: exitFailure}
			}
			return nil
		},
	})
	return contractCmd
}

// checkRepo validates both contract files of one repository checkout and
// reports whether the repository is valid. A missing file is a note, not an
// error (a repository that adopts nothing needs no runbook), but at least one
// of the two must exist.
func checkRepo(dir string, stdout, stderr io.Writer) bool {
	base := filepath.Join(dir, ".github", "drover")
	fmt.Fprintf(stdout, "%s\n", dir)
	ok, found := true, 0

	relPath := filepath.Join(base, "release.md")
	switch rel, err := loadRelease(relPath); {
	case errors.Is(err, fs.ErrNotExist):
		fmt.Fprintln(stdout, "  release.md: not found")
	case err != nil:
		ok = false
		found++
		fmt.Fprintf(stderr, "%s: %v\n", relPath, err)
		fmt.Fprintln(stdout, "  release.md: INVALID")
	default:
		found++
		describeRelease(stdout, rel)
	}

	rbPath := filepath.Join(base, "runbook.md")
	switch rb, err := loadRunbook(rbPath); {
	case errors.Is(err, fs.ErrNotExist):
		fmt.Fprintln(stdout, "  runbook.md: not found")
	case err != nil:
		ok = false
		found++
		fmt.Fprintf(stderr, "%s: %v\n", rbPath, err)
		fmt.Fprintln(stdout, "  runbook.md: INVALID")
	default:
		found++
		describeRunbook(stdout, rb)
	}

	if found == 0 {
		fmt.Fprintf(stderr, "%s: no release.md or runbook.md found\n", base)
		return false
	}
	if ok {
		fmt.Fprintln(stdout, "  result: OK")
	} else {
		fmt.Fprintln(stdout, "  result: INVALID")
	}
	return ok
}

func loadRelease(path string) (*contract.Release, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return contract.ParseRelease(f)
}

func loadRunbook(path string) (*contract.Runbook, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return contract.ParseRunbook(f)
}

func describeRelease(w io.Writer, r *contract.Release) {
	fmt.Fprintf(w, "  release.md: %d component(s)\n", len(r.Components))
	for _, c := range r.Components {
		if c.Trigger != "" {
			fmt.Fprintf(w, "    %s: trigger %s on branches [%s], paths [%s]\n",
				c.Name, c.Trigger, strings.Join(c.Branches, ", "), strings.Join(c.Paths, ", "))
		} else {
			fmt.Fprintf(w, "    %s: adopt-only\n", c.Name)
		}
		for _, t := range c.Targets {
			fmt.Fprintf(w, "      -> %s [%s]\n", t.Repo, strings.Join(t.Branches, ", "))
		}
		for _, a := range c.Adopts {
			fmt.Fprintf(w, "      <- %s (%s)\n", a.Upstream, a.Component)
		}
	}
}

func describeRunbook(w io.Writer, b *contract.Runbook) {
	fmt.Fprintf(w, "  runbook.md: %d precondition(s), %d gate(s), wait-for [%s], max-attempts %d\n",
		len(b.Preconditions), len(b.Gates), strings.Join(b.WaitFor, ", "), b.MaxAttempts)
	fmt.Fprintf(w, "    protected paths: [%s]\n", strings.Join(b.ProtectedPaths, ", "))
}
