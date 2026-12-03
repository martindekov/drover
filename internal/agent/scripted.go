package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
)

// ScriptedRunner performs the edit of the DESIGN.md Section 16 scenario with
// plain code, with no model: it copies charts/<component> from the upstream
// checkout into the target, then sets the chart version. On the release
// branch the version continues the prerelease counter of the base
// (1.10.0-dev.0 -> 1.10.0-dev.1); on any other branch it is the placeholder
// 0.0.0-dev. It stands in for the agent in tests and the demo, so the
// code-decided parts of a hop can be checked without model variance.
type ScriptedRunner struct {
	// ReleaseBranch is the branch whose version is bumped. Default "release".
	ReleaseBranch string
}

const (
	placeholderVersion = "0.0.0-dev"
	chartFile          = "Chart.yaml"
)

var (
	versionLine = regexp.MustCompile(`(?m)^version:\s*(\S+)\s*$`)
	counterTail = regexp.MustCompile(`^(.*-dev\.)(\d+)$`)
)

func (runner ScriptedRunner) Run(ctx context.Context, task Task) (Result, error) {
	chartDir := filepath.Join("charts", task.Component)
	baseVersion := versionAtHead(ctx, task.WorkDir, filepath.Join(chartDir, chartFile))

	destination := filepath.Join(task.WorkDir, chartDir)
	if err := os.RemoveAll(destination); err != nil {
		return Result{}, err
	}
	if err := os.CopyFS(destination, os.DirFS(filepath.Join(task.UpstreamPath, chartDir))); err != nil {
		return Result{}, fmt.Errorf("copy %s from upstream: %w", chartDir, err)
	}

	version := placeholderVersion
	if task.TargetBranch == releaseBranch(runner.ReleaseBranch) {
		version = bump(baseVersion)
	}
	if err := setVersion(filepath.Join(destination, chartFile), version); err != nil {
		return Result{}, err
	}
	return Result{Summary: fmt.Sprintf("Copied %s from upstream and set the chart version to %s.", chartDir, version)}, nil
}

func releaseBranch(configured string) string {
	if configured == "" {
		return "release"
	}
	return configured
}

// versionAtHead reads the chart version the base branch has, so a retried run
// bumps from the base and not from its own earlier edit. Empty when absent.
func versionAtHead(ctx context.Context, dir, chartPath string) string {
	output, err := exec.CommandContext(ctx, "git", "-C", dir, "show", "HEAD:"+filepath.ToSlash(chartPath)).Output()
	if err != nil {
		return ""
	}
	if match := versionLine.FindSubmatch(output); match != nil {
		return string(match[1])
	}
	return ""
}

// bump increments the "-dev.N" counter. A base without one starts at dev.0.
func bump(baseVersion string) string {
	match := counterTail.FindStringSubmatch(baseVersion)
	if match == nil {
		return "0.0.0-dev.0"
	}
	counter, _ := strconv.Atoi(match[2])
	return match[1] + strconv.Itoa(counter+1)
}

func setVersion(chartPath, version string) error {
	content, err := os.ReadFile(chartPath)
	if err != nil {
		return err
	}
	if !versionLine.Match(content) {
		return fmt.Errorf("%s has no version line", chartPath)
	}
	return os.WriteFile(chartPath, versionLine.ReplaceAll(content, []byte("version: "+version)), 0o644)
}
